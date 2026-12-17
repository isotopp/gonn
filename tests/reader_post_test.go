package tests

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"mime"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gonn/internal/article"
	"gonn/internal/outbound"
	"gonn/internal/reader"
)

func TestReaderPOSTInjectsOneCrosspostAndRejectsWholeInvalidSubmissions(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	firstPeer := newDownstreamFixture(t, false, nil)
	secondPeer := newDownstreamFixture(t, false, nil)
	defer startControlTestDaemon(t, binary, site)()
	control := func(args ...string) string { return controlTestCommand(t, binary, site, true, args...) }
	control("config", "set", "path-identity", "submit.example.net")
	const complaints = "abuse@example.net"
	control("config", "set", "mail-complaints-to", complaints)
	controlTestCommand(t, binary, site, false, "config", "set", "mail-complaints-to", "bad address")
	controlTestCommand(t, binary, site, false, "config", "set", "mail-complaints-to", "abuse@example.net\r\nPath: injected!")
	if got := control("config", "show"); !strings.Contains(got, "mail-complaints-to: "+complaints) {
		t.Fatalf("active complaints setting missing: %q", got)
	}
	for _, name := range []string{"local.one", "local.two", "local.three", "local.four", "local.five", "local.six", "local.hidden"} {
		control("group", "add", name)
	}
	control("group", "add", "local.moderated", "--moderated")
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-reader\n"), 0600); err != nil {
		t.Fatal(err)
	}
	const permission = "local.*,!local.hidden"
	control("reader", "add", "reader-fixture", "--groups", permission, "--password-file", secret)
	control("config", "set", "reader.implicit-tls", "127.0.0.1:0")
	control("config", "set", "reader.enabled", "true")
	conn, read := connectReaderFixture(t, site, transitTestAddress(t, control("stats"), "reader implicit TLS"), false)
	defer conn.Close()
	// POST's replies before and after the login are tested in
	// internal/nntp; the moderated flag set here is listed as "n".
	readerFixtureAuth(t, conn, read, "reader-fixture", "fixture-reader", 281)
	checkBrowseLines(t, conn, read, "LIST ACTIVE local.moderated", "215", "local.moderated 0 1 n")
	if show := control("config", "show"); !strings.Contains(show, "crosspost-limit: 5") {
		t.Fatalf("missing default crosspost limit in configuration: %q", show)
	}
	controlTestCommand(t, binary, site, false, "config", "set", "articles.crosspost-limit", "0")

	setDownstream(t, binary, site, firstPeer.address, "--tls-ca", firstPeer.ca)
	subscribeDownstream(t, binary, site)
	peerSecret := filepath.Join(t.TempDir(), "peer-password")
	if err := os.WriteFile(peerSecret, []byte("fixture-outbound\n"), 0600); err != nil {
		t.Fatal(err)
	}
	control("peer", "outbound", "set", "second", secondPeer.address, "remote-login", "--password-file", peerSecret, "--tls-ca", secondPeer.ca)
	control("peer", "subscription", "limit", "second", "local.two")
	control("peer", "subscription", "request", "second", "*")
	control("peer", "outbound", "set", "excluded", "127.0.0.1:1", "remote-login", "--password-file", peerSecret)
	control("peer", "subscription", "limit", "excluded", "local.hidden")
	control("peer", "subscription", "request", "excluded", "*")

	const mime = "MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: quoted-printable\r\n"
	const folded = "sUbJeCt: Reader article\r\n\tfolded subject\r\n"
	const body = ".dot-stuffed line\r\n=E2=82=AC\r\n"
	proto := func(groups, extra, content string) string {
		return "From: Reader <reader@example.net>\r\nNewsgroups: " + groups + "\r\n" + folded + mime + extra + "\r\n" + content
	}
	submit := func(raw string, want int) {
		t.Helper()
		browseResponse(t, conn, read, "POST", "340")
		sendIHAVEBody(t, conn, read, raw, want)
	}
	submit(proto("local.one,local.two", "", body), 240)
	a := firstPeer.receive(t)
	b := secondPeer.receive(t)
	if a.kind != "article" || a.id == "" || b.kind != "article" || b.id != a.id || string(b.raw) != string(a.raw) {
		t.Fatalf("crosspost delivery differed between eligible peers: %+v, %+v", a, b)
	}
	parsed, err := article.Parse(a.raw)
	if err != nil || parsed.MessageID != a.id || !strings.HasSuffix(a.id, "@submit.example.net>") ||
		parsed.Headers.Get("Date") == "" || parsed.Headers.Get("Injection-Date") == "" {
		t.Fatalf("invalid injected article: %q, %v", a.raw, err)
	}
	checkPostingTrace(t, parsed, "submit.example.net", "127.0.0.1", complaints)
	head := browseLines(t, conn, read, "HEAD "+a.id, "221")
	retained, err := article.Parse([]byte(strings.Join(head, "\r\n") + "\r\n\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	checkPostingTrace(t, retained, "submit.example.net", "127.0.0.1", complaints)
	if got := parsed.Headers.Values("Cancel-Lock"); len(got) != 1 || !strings.HasPrefix(got[0], "sha256:") ||
		!strings.Contains(string(a.raw), folded+mime) || !strings.HasSuffix(string(a.raw), "\r\n\r\n"+body) {
		t.Fatalf("injected article changed its MIME bytes or lacks a site lock: %q", a.raw)
	}
	for _, group := range []string{"local.one", "local.two"} {
		browseResponse(t, conn, read, "GROUP "+group, "211 1 1 1 "+group)
		browseResponse(t, conn, read, "STAT 1", "223 1 "+a.id)
	}
	checkBrowseLines(t, conn, read, "BODY "+a.id, "222 0 "+a.id, "..dot-stuffed line", "=E2=82=AC")

	const overDefault = "<reader-over-default@example.net>"
	submit(proto("local.one,local.two,local.three,local.four,local.five,local.six", "Message-ID: "+overDefault+"\r\n", body), 441)
	control("config", "set", "articles.crosspost-limit", "2")
	accounts, err := reader.ReadAccounts(filepath.Join(site, "nnrp"))
	if err != nil {
		t.Fatal(err)
	}
	accountID := accounts["reader-fixture"].AccountID
	checkLock := func(id string, body article.Parsed, head []string, wantClient ...string) {
		t.Helper()
		db := openArticles(t, site)
		defer db.Close()
		key, found, err := db.OwnedPostKey(t.Context(), id, accountID, time.Now())
		if err != nil || !found {
			t.Fatalf("published ID %s has no owner key: %v, %v", id, found, err)
		}
		digest := sha256.Sum256([]byte(base64.StdEncoding.EncodeToString(key[:])))
		want := strings.Join(append(wantClient, "sha256:"+base64.StdEncoding.EncodeToString(digest[:])), " ")
		locks := body.Headers.Values("Cancel-Lock")
		if len(locks) != 1 || locks[0] != want {
			t.Fatalf("forwarded post %s has incorrect lock values: %q, want %q", id, locks, want)
		}
		headLockFields := 0
		var headLock strings.Builder
		for i, line := range head {
			field, value, _ := strings.Cut(line, ":")
			if strings.EqualFold(field, "Cancel-Key") {
				t.Fatalf("reader saw a Cancel-Key on ordinary post %s", id)
			}
			if !strings.EqualFold(field, "Cancel-Lock") {
				continue
			}
			headLockFields++
			headLock.WriteString(value)
			for _, continuation := range head[i+1:] {
				if !strings.HasPrefix(continuation, " ") && !strings.HasPrefix(continuation, "\t") {
					break
				}
				headLock.WriteString(continuation)
			}
		}
		if headLockFields != 1 || strings.Join(strings.Fields(headLock.String()), " ") != want {
			t.Fatalf("retrieved post %s has incorrect lock values: %q, want %q", id, headLock.String(), want)
		}
	}
	checkLock(a.id, parsed, browseLines(t, conn, read, "HEAD "+a.id, "221"))
	checkUnknown := func(id string) {
		t.Helper()
		db := openArticles(t, site)
		defer db.Close()
		if known, err := db.Known(t.Context(), id); known || err != nil {
			t.Fatalf("rejected post %s entered history: %v, %v", id, known, err)
		}
	}
	checkUnknown(overDefault)
	for i, test := range []struct{ groups, extra string }{
		{"local.one,local.hidden", ""},
		{"local.one,local.unknown", ""},
		{"local.one,local.moderated", "Approved: forged@example.net\r\n"},
		{"local.one,local.two,local.three", ""},
		{"local.one,local.two", "Control: newgroup local.new\r\n"},
		{"local.one,local.two", "Supersedes: malformed-target\r\n"},
		{"local.one", "Xref: other.example local.one:1\r\n"},
		{"local.one", "Injection-Info: other.example\r\n"},
		{"local.one", "Path: other.example!.POSTED!not-for-mail\r\n"},
	} {
		id := fmt.Sprintf("<reader-rejected-%d@example.net>", i)
		submit(proto(test.groups, test.extra+"Message-ID: "+id+"\r\n", body), 441)
		checkUnknown(id)
	}
	const inFlight = "<reader-policy-change@example.net>"
	browseResponse(t, conn, read, "POST", "340")
	control("reader", "groups", "reader-fixture", "local.one")
	sendIHAVEBody(t, conn, read, proto("local.one,local.two", "Message-ID: "+inFlight+"\r\n", body), 441)
	checkUnknown(inFlight)
	control("reader", "groups", "reader-fixture", permission)
	const revoked = "<reader-disabled-in-flight@example.net>"
	browseResponse(t, conn, read, "POST", "340")
	control("reader", "disable", "reader-fixture")
	sendIHAVEBody(t, conn, read, proto("local.one", "Message-ID: "+revoked+"\r\n", body), 441)
	checkUnknown(revoked)
	control("reader", "enable", "reader-fixture")
	// The connection does not come back with the account.
	browseResponse(t, conn, read, "GROUP local.one", "480")
	conn, read = connectReaderFixture(t, site, transitTestAddress(t, control("stats"), "reader implicit TLS"), false)
	defer conn.Close()
	readerFixtureAuth(t, conn, read, "reader-fixture", "fixture-reader", 281)
	control("storage", "rule", "set", "discard-local-four", "--groups", "local.four", "--to", "trash", "--before", "default")
	control("storage", "sync")
	const trashed = "<reader-unretained@example.net>"
	submit(proto("local.four", "Message-ID: "+trashed+"\r\n", body), 441)
	checkUnknown(trashed)
	for _, group := range []string{"local.one", "local.two"} {
		browseResponse(t, conn, read, "GROUP "+group, "211 1 1 1 "+group)
		browseResponse(t, conn, read, "STAT 1", "223 1 "+a.id)
	}
	waitDownstreamQueueEmpty(t, site)
	for _, peer := range []downstreamFixture{firstPeer, secondPeer} {
		select {
		case event := <-peer.events:
			t.Fatalf("unexpected downstream event after one accepted crosspost: %+v", event)
		default:
		}
	}
	if _, err := os.Stat(filepath.Join(site, "peers", "excluded", outbound.QueueFile)); !os.IsNotExist(err) {
		t.Fatalf("an ineligible peer has an outbound queue: %v", err)
	}

	const suppliedID = "<Reader-Supplied@example.net>"
	date := time.Now().UTC().Add(-time.Minute).Format(time.RFC1123Z)
	const clientLock = "sha256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	const secondLock = "other:YWJjZA=="
	const suppliedLock = "Cancel-Lock: " + clientLock + "\r\n (comment) sha256:fixture " + secondLock + "\r\n"
	extra := "Message-ID: " + suppliedID + "\r\nDate: " + date + "\r\nPath: not-for-mail\r\n" + suppliedLock
	submit(proto("local.three", extra, body), 240)
	submit(proto("local.three", extra, body), 441)
	delivered := firstPeer.receive(t)
	if got := string(delivered.raw); delivered.kind != "article" || delivered.id != suppliedID ||
		!strings.Contains(got, "Message-ID: "+suppliedID+"\r\nDate: "+date+"\r\n") ||
		strings.Contains(got, "Injection-Date:") {
		t.Fatalf("supplied post headers changed or generated a duplicate: %q", delivered.raw)
	}
	browseResponse(t, conn, read, "GROUP local.three", "211 1 1 1 local.three")
	browseResponse(t, conn, read, "STAT 1", "223 1 "+suppliedID)
	waitDownstreamQueueEmpty(t, site)
	select {
	case event := <-secondPeer.events:
		t.Fatalf("the second peer unexpectedly received the single-group post: %+v", event)
	default:
	}

	// The configured maximum applies to reader submissions only.
	configureIHAVEPeer(t, binary, site)
	upstream, feed := dialIHAVEPeer(t, binary, site)
	defer upstream.Close()
	const transitID = "<transit-after-reader-post@192.168.1.10>"
	offerArticle(t, upstream, feed, transitID,
		ihaveArticle(transitID, "local.three,local.five,local.six", time.Now(), "", body), 235)
	forwarded := firstPeer.receive(t)
	if forwarded.kind != "article" || forwarded.id != transitID ||
		!strings.Contains(string(forwarded.raw), "Path: submit.example.net!.MISMATCH.upstream!source.example!!other.example!.POSTED!not-for-mail\r\n") {
		t.Fatalf("reader posting settings disrupted normal transit: %+v", forwarded)
	}
	waitDownstreamQueueEmpty(t, site)
	postID := func(id string) string {
		t.Helper()
		extra := "Date: " + date + "\r\n" + suppliedLock
		if id != "" {
			extra = "mEsSaGe-Id:\t" + id + "\r\n" + extra
		}
		browseResponse(t, conn, read, "POST", "340")
		if _, err := fmt.Fprint(conn, proto("local.three", extra, "fixture\r\n"), ".\r\n"); err != nil {
			t.Fatal(err)
		}
		reply, err := read.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSuffix(reply, "\r\n")
	}
	for _, test := range []struct{ supplied, published string }{
		{"<Loop@127.0.0.1>", "<Loop@submit.example.net>"},
		{"<Private10@10.0.0.1>", "<Private10@submit.example.net>"},
		{"<Private172@[172.31.0.1]>", "<Private172@submit.example.net>"},
		{"<Private192@192.168.1.10>", "<Private192@submit.example.net>"},
		{"<Public@172.32.0.1>", "<Public@172.32.0.1>"},
		{"<IPv6@[IPv6:2001:db8::1]>", "<IPv6@[IPv6:2001:db8::1]>"},
		{"<DNS@News.Example.NET>", "<DNS@News.Example.NET>"},
	} {
		if got := postID(test.supplied); got != "240 Article received "+test.published {
			t.Fatalf("POST %s: %q, want %s", test.supplied, got, test.published)
		}
		headers := browseLines(t, conn, read, "HEAD "+test.published, "221")
		if !slices.ContainsFunc(headers, func(line string) bool {
			field, value, _ := strings.Cut(line, ":")
			return strings.EqualFold(field, "Message-ID") && strings.TrimSpace(value) == test.published
		}) {
			t.Fatalf("HEAD %s missing published Message-ID: %q", test.published, headers)
		}
		event := firstPeer.receive(t)
		parsed, err := article.Parse(event.raw)
		if err != nil || event.id != test.published || parsed.MessageID != test.published ||
			parsed.Headers.Get("Injection-Date") != "" {
			t.Fatalf("forwarded post %s: %+v, %v", test.supplied, event, err)
		}
		checkLock(test.published, parsed, headers, clientLock, secondLock)
		if test.supplied != test.published {
			if _, found, err := openArticles(t, site).OwnedPostKey(t.Context(), test.supplied, accountID, time.Now()); err != nil || found {
				t.Fatalf("unpublished ID %s has an owner record: %v, %v", test.supplied, found, err)
			}
		}
		if test.supplied == test.published && !strings.Contains(string(event.raw), "mEsSaGe-Id:\t"+test.supplied+"\r\n") {
			t.Fatalf("preserved Message-ID header changed for %s", test.supplied)
		}
	}
	for _, id := range []string{"<Loop@127.0.0.1>", "<Loop@submit.example.net>"} {
		if reply := postID(id); reply != "441 Posting failed: Message-ID is already known" {
			t.Fatalf("retry %s: %q", id, reply)
		}
	}
	control("config", "set", "path-identity", "gonn")
	for _, id := range []string{"", "<Requires-FQDN@127.0.0.2>"} {
		if reply := postID(id); !strings.HasPrefix(reply, "441 ") || !strings.Contains(reply, "path-identity") {
			t.Fatalf("POST %q without a qualified site name: %q", id, reply)
		}
	}

	control("config", "set", "mail-complaints-to", "")
	if got := control("config", "show"); strings.Contains(got, "mail-complaints-to:") {
		t.Fatalf("cleared complaints setting still active: %q", got)
	}
	checkAddress := func(ip, id string) {
		t.Helper()
		if got := postID(id); got != "240 Article received "+id {
			t.Fatalf("POST over %s: %q", ip, got)
		}
		event := firstPeer.receive(t)
		parsed, err := article.Parse(event.raw)
		if err != nil || event.id != id {
			t.Fatalf("forwarded post over %s: %+v, %v", ip, event, err)
		}
		checkPostingTrace(t, parsed, "gonn", ip, "")
	}
	checkAddress("127.0.0.1", "<ClearComplaints@example.net>")
	t.Run("IPv6 connection", func(t *testing.T) {
		listener, err := net.Listen("tcp6", "[::1]:0")
		if err != nil {
			t.Skipf("IPv6 loopback unavailable: %v", err)
		}
		listener.Close()
		control("config", "set", "reader.implicit-tls", "[::1]:0")
		conn, read = connectReaderFixture(t, site, transitTestAddress(t, control("stats"), "reader implicit TLS"), false)
		defer conn.Close()
		readerFixtureAuth(t, conn, read, "reader-fixture", "fixture-reader", 281)
		checkAddress("::1", "<IPv6Trace@example.net>")
	})

}

func checkPostingTrace(t *testing.T, parsed article.Parsed, site, addr, complaints string) {
	t.Helper()
	info := parsed.Headers.Get("Injection-Info")
	identity, params, err := mime.ParseMediaType(info)
	pathHost := postedPathHost(t, info, addr)
	if err != nil || identity != site || params["mail-complaints-to"] != complaints ||
		len(params) != 1 && complaints == "" || len(params) != 2 && complaints != "" {
		t.Fatalf("unexpected Injection-Info %q for site %s and complaints address %q: %v", info, site, complaints, err)
	}
	if want, got := site+"!.POSTED."+pathHost+"!not-for-mail", parsed.Headers.Get("Path"); got != want {
		t.Fatalf("Path = %q, want %q", got, want)
	}
}

// postedPathHost returns the host that Path must name after .POSTED for a
// post from addr with the given Injection-Info. That is the address, or its
// reverse name where the machine has a fully qualified one: some systems
// list localhost.localdomain for 127.0.0.1 in /etc/hosts.
func postedPathHost(t *testing.T, injectionInfo, addr string) string {
	t.Helper()
	_, params, err := mime.ParseMediaType(injectionInfo)
	if err != nil {
		t.Fatalf("Injection-Info %q: %v", injectionInfo, err)
	}
	host := params["posting-host"]
	if host == addr {
		return addr
	}
	name, found := strings.CutSuffix(host, ":"+addr)
	if !found || name == "" {
		t.Fatalf("posting-host %q does not report the connection address %s", host, addr)
	}
	return name
}
