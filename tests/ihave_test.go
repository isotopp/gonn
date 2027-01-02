package tests

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articles/articlestest"
	"github.com/isotopp/gonn/internal/spool"
)

func TestIHAVEAdmission(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	if err := os.WriteFile(filepath.Join(site, "storage.yaml"), []byte(
		"rules:\n"+
			"  - name: keep\n    groups: local.keep\n    to: default\n"+
			"  - name: discard\n    groups: local.drop\n    to: trash\n"+
			"  - name: fallback\n    groups: '*'\n    to: default\n"), 0600); err != nil {
		t.Fatal(err)
	}
	stop := startControlTestDaemon(t, binary, site)
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
	conn, reader := dialIHAVEPeer(t, binary, site)
	defer conn.Close()

	// The reply codes of IHAVE are tested in internal/nntp; this test is
	// the end-to-end one of filing over IHAVE: storage rules, crosspost
	// metadata, the stored bytes, and the history window.
	const acceptedID = "<Exact.Case@Example.NET>"
	now := time.Now().UTC().Truncate(time.Second)
	old := now.AddDate(0, 0, -91)
	accepted := ihaveArticle(acceptedID, "local.carried,\r\n local.keep, local.drop", old, "Injection-Date: "+now.Format(time.RFC1123Z)+"\r\n", ".one leading dot\r\n..two leading dots\r\n")
	offerArticle(t, conn, reader, acceptedID, accepted, 235)

	const trashID = "<trash@Example.NET>"
	offerArticle(t, conn, reader, trashID, ihaveArticle(trashID, "local.carried,local.drop", now, "", "discard this body\r\n"), 235)
	sendNNTPCommand(t, conn, reader, "IHAVE "+trashID, 435)

	// An article older than the history window is rejected, and the next
	// offer is refused.
	const tooOld = "<too-old@Example.NET>"
	offerArticle(t, conn, reader, tooOld, ihaveArticle(tooOld, "local.carried", old, "", "old\r\n"), 437)
	sendNNTPCommand(t, conn, reader, "IHAVE "+tooOld, 435)
	sendNNTPCommand(t, conn, reader, "QUIT", 205)
	stop()

	db := openArticles(t, site)
	buffer, err := spool.Open(filepath.Join(site, "storage", "default.cycbuff"))
	if err != nil {
		t.Fatal(err)
	}
	defer buffer.Close()
	_, record := articlestest.Lookup(t, db.Store, acceptedID)
	if record == nil {
		t.Fatal("the accepted article has no body")
	}
	if posted := db.reference(t, acceptedID).PostedAt; !posted.Equal(now) ||
		!reflect.DeepEqual(record.Memberships, []articles.GroupMembership{{Group: "local.carried", Number: 1}}) {
		t.Fatalf("unexpected crosspost metadata: posted %s, %+v", posted, record)
	}
	raw, err := buffer.Read(record.Token)
	if err != nil || !bytes.Equal(raw, []byte(relayedArticle(accepted, defaultPathIdentity))) {
		t.Fatalf("stored article = %q, %v; want the original with the site in Path %q", raw, err, accepted)
	}
	for _, id := range []string{trashID, tooOld} {
		if known, article := articlestest.Lookup(t, db.Store, id); !known || article != nil {
			t.Fatalf("%s: known %v, article %+v; want history only", id, known, article)
		}
	}
}

func TestIHAVEStorageFailureCanRetry(t *testing.T) {
	t.Parallel()
	// The free space is the article store's own limit here.
	setDaemonEnv(t, "GONN_MIN_FREE", "0")
	binary := buildFaultsTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	defer stop()
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")

	conn, reader := dialIHAVEPeer(t, binary, site)
	defer conn.Close()
	setFaults(t, site, "space articles 0")
	offerUntil(t, conn, reader, "full", 436)

	const id = "<storage-retry@example.net>"
	raw := ihaveArticle(id, "local.carried", time.Now(), "", "retry this body\r\n")
	sendNNTPCommand(t, conn, reader, "IHAVE "+id, 436)
	setFaults(t, site)
	// The article itself is tried again until there is space.
	waitUntil(t, "the article to be filed", func() (bool, any) {
		line := tryArticle(t, conn, reader, id, raw)
		return strings.HasPrefix(line, "235 "), line
	})
	sendNNTPCommand(t, conn, reader, "IHAVE "+id, 435)
}

func configureIHAVEPeer(t *testing.T, binary, site string) {
	t.Helper()
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, true, "peer", "inbound", "set", "upstream", "feed-login", "--password-file", secret)
}

func dialIHAVEPeer(t *testing.T, binary, site string) (net.Conn, *bufio.Reader) {
	t.Helper()
	status := controlTestCommand(t, binary, site, true, "stats")
	return loginIHAVEPeer(t, transitTestAddress(t, status, "NNTP implicit TLS"), site)
}

// loginIHAVEPeer logs in as the peer of configureIHAVEPeer. The certificate is in the
// directory site.
func loginIHAVEPeer(t *testing.T, address, site string) (net.Conn, *bufio.Reader) {
	t.Helper()
	conn := dialTransitTest(t, address)
	secured := tls.Client(conn, transitTestCertificate(t, site))
	if err := secured.Handshake(); err != nil {
		_ = conn.Close()
		t.Fatal(err)
	}
	reader := bufio.NewReader(secured)
	expectNNTPResponse(t, reader, 201)
	sendNNTPCommand(t, secured, reader, "AUTHINFO USER feed-login", 381)
	sendNNTPCommand(t, secured, reader, "AUTHINFO PASS fixture-secret", 281)
	return secured, reader
}

func ihaveArticle(id, groups string, date time.Time, extra, body string) string {
	return "Message-ID: " + id + "\r\n" +
		"Newsgroups: " + groups + "\r\n" +
		"Date: " + date.Format(time.RFC1123Z) + "\r\n" +
		"From: Poster <poster@example.net>\r\n" +
		"Path: source.example!!other.example!.POSTED!not-for-mail\r\n" +
		"Subject: Fixture\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n" +
		extra + "\r\n" + body
}

// defaultPathIdentity is the path identity of a site that has not set one.
const defaultPathIdentity = "gonn"

// relayedArticle is raw as a site with the given path identity stores and
// serves it after accepting it from the peer of configureIHAVEPeer: with
// the site and a Path diagnostic before the Path it arrived with (RFC 5537
// section 3.2.1). The peer has no Path identities, so its name is its
// identity, and ihaveArticle's leftmost identity does not match it.
func relayedArticle(raw, identity string) string {
	return strings.Replace(raw, "Path: ", "Path: "+identity+"!.MISMATCH.upstream!", 1)
}

// offerUntil offers new articles until one gets the reply code, because the
// article store looks at the free space only twice a second.
func offerUntil(t *testing.T, conn net.Conn, reader *bufio.Reader, prefix string, code int) {
	t.Helper()
	n := 0
	waitUntil(t, fmt.Sprintf("an article to get %d", code), func() (bool, any) {
		n++
		id := fmt.Sprintf("<%s-until-%d@example.net>", prefix, n)
		line := tryArticle(t, conn, reader, id, ihaveArticle(id, "local.carried", time.Now(), "", "tried\r\n"))
		return strings.HasPrefix(line, strconv.Itoa(code)+" "), line
	})
}

// tryArticle offers an article, sends it if it is wanted, and returns the last
// reply.
func tryArticle(t *testing.T, conn net.Conn, reader *bufio.Reader, id, raw string) string {
	t.Helper()
	if _, err := fmt.Fprintf(conn, "IHAVE %s\r\n", id); err != nil {
		t.Fatal(err)
	}
	line, err := reader.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(line, "335 ") {
		return line
	}
	return sendArticle(t, conn, reader, raw)
}

func offerArticle(t *testing.T, conn net.Conn, reader *bufio.Reader, id, raw string, want int) {
	t.Helper()
	sendNNTPCommand(t, conn, reader, "IHAVE "+id, 335)
	sendIHAVEBody(t, conn, reader, raw, want)
}

func sendIHAVEBody(t *testing.T, conn net.Conn, reader *bufio.Reader, raw string, want int) {
	t.Helper()
	writeArticle(t, conn, raw)
	expectNNTPResponse(t, reader, want)
}

// sendArticle sends the article of a command and returns the reply.
func sendArticle(t *testing.T, conn net.Conn, reader *bufio.Reader, raw string) string {
	t.Helper()
	writeArticle(t, conn, raw)
	line, err := reader.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	return line
}

func writeArticle(t *testing.T, conn net.Conn, raw string) {
	t.Helper()
	var wire strings.Builder
	for line := range strings.SplitAfterSeq(raw, "\r\n") {
		if strings.HasPrefix(line, ".") {
			wire.WriteByte('.')
		}
		wire.WriteString(line)
	}
	if _, err := fmt.Fprint(conn, wire.String(), ".\r\n"); err != nil {
		t.Fatal(err)
	}
}
