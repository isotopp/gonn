package tests

import (
	"bufio"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"gonn/internal/article"
	"gonn/internal/spool"
)

func TestReaderWithdrawsOwnedPosts(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	buffer := filepath.Join(site, "storage", "default.cycbuff")
	if err := os.Remove(buffer); err != nil {
		t.Fatal(err)
	}
	if err := spool.Create(buffer, 16<<10); err != nil {
		t.Fatal(err)
	}
	fixture := newDownstreamFixture(t, false, nil)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	defer func() { stop() }()
	control := func(args ...string) string { return controlTestCommand(t, binary, site, true, args...) }
	control("operator", "config", "set", "path-identity", "submit.example.net")
	control("operator", "group", "add", "local.carried")
	control("operator", "config", "set", "reader.implicit-tls", "127.0.0.1:0")
	control("operator", "config", "set", "reader.enabled", "true")
	password := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(password, []byte("fixture-reader\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"owner", "other"} {
		control("user", "add", name, "--groups", "local.carried", "--password-file", password)
	}
	connect := func(name, secret string) (net.Conn, *bufio.Reader) {
		t.Helper()
		conn, read := connectReaderFixture(t, site, transitTestAddress(t, control("stats"), "reader implicit TLS"), false)
		t.Cleanup(func() { conn.Close() })
		readerFixtureAuth(t, conn, read, name, secret, 281)
		return conn, read
	}
	post := func(conn net.Conn, read *bufio.Reader, id, fields, body string, status int) {
		t.Helper()
		browseResponse(t, conn, read, "POST", "340")
		sendIHAVEBody(t, conn, read, "From: reader@example.net\r\nSubject: Reader post\r\n"+
			"Message-ID: "+id+"\r\nNewsgroups: local.carried\r\n"+fields+"\r\n"+body+"\r\n", status)
	}
	owner, ownerRead := connect("owner", "fixture-reader")
	other, otherRead := connect("other", "fixture-reader")
	setDownstream(t, binary, site, "127.0.0.1:1", "--tls-ca", fixture.ca)
	subscribeDownstream(t, binary, site)

	const submitted = "<Target@127.0.0.1>"
	const target = "<Target@submit.example.net>"
	const cancellation = "<Cancel@submit.example.net>"
	const clientKey = "sha256:d3Jvbmc="
	post(owner, ownerRead, submitted, "", "target", 240)
	header := browseLines(t, owner, ownerRead, "HEAD "+target, "221")
	original, err := article.Parse([]byte(strings.Join(header, "\r\n") + "\r\n\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	cancel := "Control: CaNcEl " + target + "\r\nCancel-Key: " + clientKey + " bad\r\n"
	post(other, otherRead, cancellation, cancel, "cancel", 441)
	browseResponse(t, owner, ownerRead, "STAT "+target, "223")
	post(owner, ownerRead, "<Malformed@example.net>", "Control: cancel "+target+" extra\r\n", "cancel", 441)
	post(owner, ownerRead, "<Duplicate@example.net>", cancel+"Control: cancel "+target+"\r\n", "cancel", 441)
	post(owner, ownerRead, "<Alternate@example.net>", cancel+"Also-Control: cancel "+target+"\r\n", "cancel", 441)
	post(owner, ownerRead, "<Mixed@example.net>", cancel+"Supersedes: "+target+"\r\n", "cancel", 441)
	post(owner, ownerRead, "<Self@example.net>", "Control: cancel <Self@example.net>\r\n", "cancel", 441)
	if err := os.WriteFile(password, []byte("fixture-rotated\n"), 0600); err != nil {
		t.Fatal(err)
	}
	control("user", "rotate", "owner", "--password-file", password)
	stop()
	stop = sync.OnceFunc(startControlTestDaemon(t, binary, site))
	owner, ownerRead = connect("owner", "fixture-rotated")
	post(owner, ownerRead, cancellation, cancel, "cancel", 240)
	browseResponse(t, owner, ownerRead, "STAT "+target, "430")

	setDownstream(t, binary, site, fixture.address)
	receive := func(id string) article.Parsed {
		t.Helper()
		event := fixture.receive(t)
		parsed, err := article.Parse(event.raw)
		if err != nil || event.kind != "article" || event.id != id {
			t.Fatalf("expected downstream article %s, got %+v: %v", id, event, err)
		}
		return parsed
	}
	parsed := receive(cancellation)
	keys := strings.Fields(parsed.Headers.Get("Cancel-Key"))
	if len(parsed.Headers.Values("Cancel-Key")) != 1 || len(keys) != 2 || !slices.Contains(keys, clientKey) {
		t.Fatalf("expected one combined Cancel-Key field, got %q", parsed.Headers.Values("Cancel-Key"))
	}
	if len(parsed.Headers.Values("Cancel-Lock")) != 1 || !strings.HasPrefix(parsed.Headers.Get("Cancel-Lock"), "sha256:") {
		t.Fatalf("cancel article is missing its own site lock: %q", parsed.Headers.Get("Cancel-Lock"))
	}
	for _, key := range keys {
		if key != clientKey {
			checkSiteCancelKey(t, key, original.Headers.Get("Cancel-Lock"))
		}
	}
	waitDownstreamQueueEmpty(t, site)
	select {
	case event := <-fixture.events:
		t.Fatalf("unexpected downstream delivery: %+v", event)
	default:
	}

	other, otherRead = connect("other", "fixture-reader")
	const recreatedTarget = "<RecreatedTarget@example.net>"
	post(other, otherRead, recreatedTarget, "", "target", 240)
	receive(recreatedTarget)
	control("user", "remove", "other")
	control("user", "add", "other", "--groups", "local.carried", "--password-file", password)
	other, otherRead = connect("other", "fixture-rotated")
	post(other, otherRead, "<RecreatedCancel@example.net>", "Control: cancel "+recreatedTarget+"\r\n", "cancel", 441)
	browseResponse(t, other, otherRead, "STAT "+recreatedTarget, "223")

	control("operator", "config", "set", "articles.owner-withdrawal-window", "1ns")
	const expiredOwnership = "<ExpiredOwnership@example.net>"
	post(owner, ownerRead, expiredOwnership, "", "target", 240)
	receive(expiredOwnership)
	post(owner, ownerRead, "<ExpiredOwnerCancel@example.net>", "Control: cancel "+expiredOwnership+"\r\n", "cancel", 441)
	browseResponse(t, owner, ownerRead, "STAT "+expiredOwnership, "223")

	control("operator", "config", "set", "articles.owner-withdrawal-window", "720h")
	const expiredBody = "<ExpiredBody@example.net>"
	post(owner, ownerRead, expiredBody, "", "target", 240)
	expiredBodyLock := receive(expiredBody).Headers.Get("Cancel-Lock")
	for i := range 6 {
		id := fmt.Sprintf("<Wrap-%d@example.net>", i)
		post(owner, ownerRead, id, "", strings.Repeat("x", 3500), 240)
		receive(id)
	}
	control("operator", "expire")
	browseResponse(t, owner, ownerRead, "STAT "+expiredBody, "430")
	const expiredBodyCancel = "<ExpiredBodyCancel@example.net>"
	post(owner, ownerRead, expiredBodyCancel, "Control: cancel "+expiredBody+"\r\n", "cancel", 240)
	checkSiteCancelKey(t, receive(expiredBodyCancel).Headers.Get("Cancel-Key"), expiredBodyLock)
	browseResponse(t, owner, ownerRead, "STAT "+expiredBodyCancel, "223")
	waitDownstreamQueueEmpty(t, site)
	const originalID = "<Superseded@example.net>"
	const submittedID = "<Replacement@127.0.0.1>"
	const replacementID = "<Replacement@submit.example.net>"
	post(owner, ownerRead, originalID, "", "original", 240)
	superseded := receive(originalID)
	fields := "Supersedes: " + originalID + "\r\n"
	post(other, otherRead, submittedID, fields, "replacement", 441)
	control("operator", "group", "add", "local.denied")
	browseResponse(t, owner, ownerRead, "POST", "340")
	sendIHAVEBody(t, owner, ownerRead, "From: reader@example.net\r\nSubject: Denied replacement\r\n"+
		"Message-ID: "+submittedID+"\r\nNewsgroups: local.carried,local.denied\r\n"+fields+"\r\nreplacement\r\n", 441)
	browseResponse(t, owner, ownerRead, "STAT "+originalID, "223")
	post(owner, ownerRead, submittedID, fields, "replacement", 240)
	replacement := receive(replacementID)
	if got := replacement.Headers.Get("Supersedes"); got != originalID {
		t.Fatalf("Supersedes = %q, want %q", got, originalID)
	}
	checkSiteCancelKey(t, replacement.Headers.Get("Cancel-Key"), superseded.Headers.Get("Cancel-Lock"))
	browseResponse(t, owner, ownerRead, "STAT "+originalID, "430")
	checkBrowseLines(t, owner, ownerRead, "BODY "+replacementID, "222 0 "+replacementID, "replacement")

	const replacementCancel = "<CancelReplacement@example.net>"
	post(owner, ownerRead, replacementCancel, "Control: cancel "+replacementID+"\r\n", "cancel", 240)
	checkSiteCancelKey(t, receive(replacementCancel).Headers.Get("Cancel-Key"), replacement.Headers.Get("Cancel-Lock"))
	browseResponse(t, owner, ownerRead, "STAT "+replacementID, "430")

	const expiredReplacement = "<ReplaceExpiredBody@example.net>"
	post(owner, ownerRead, expiredReplacement, "Supersedes: "+expiredBody+"\r\n", "replacement", 240)
	checkSiteCancelKey(t, receive(expiredReplacement).Headers.Get("Cancel-Key"), expiredBodyLock)
	browseResponse(t, owner, ownerRead, "STAT "+expiredReplacement, "223")

	const expiredReplacementRefused = "<ReplaceExpiredOwnership@example.net>"
	post(owner, ownerRead, expiredReplacementRefused, "Supersedes: "+expiredOwnership+"\r\n", "replacement", 441)
	browseResponse(t, owner, ownerRead, "STAT "+expiredReplacementRefused, "430")
	waitDownstreamQueueEmpty(t, site)

	const protected = "<KeepOnWrap@example.net>"
	const nearWrap = "<NearWrap@example.net>"
	const wouldWrap = "<ReplacementWouldWrap@example.net>"
	post(owner, ownerRead, protected, "", "keep original", 240)
	receive(protected)
	post(owner, ownerRead, nearWrap, "", strings.Repeat("x", 2800), 240)
	receive(nearWrap)
	checkBrowseLines(t, owner, ownerRead, "BODY "+protected, "222 0 "+protected, "keep original")
	post(owner, ownerRead, wouldWrap, "Supersedes: "+protected+"\r\n", strings.Repeat("x", 1000), 441)
	checkBrowseLines(t, owner, ownerRead, "BODY "+protected, "222 0 "+protected, "keep original")
	browseResponse(t, owner, ownerRead, "STAT "+wouldWrap, "430")

}

func checkSiteCancelKey(t *testing.T, key, lock string) {
	t.Helper()
	scheme, encoded, _ := strings.Cut(key, ":")
	decoded, err := base64.StdEncoding.Strict().DecodeString(encoded)
	digest := sha256.Sum256([]byte(encoded))
	want := "sha256:" + base64.StdEncoding.EncodeToString(digest[:])
	if err != nil || len(decoded) != 32 || scheme != "sha256" || lock != want {
		t.Fatal("downstream site key does not match the target site lock")
	}
}
