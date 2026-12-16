package tests

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"database/sql"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gonn/internal/metadata"
	"gonn/internal/spool"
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

	db, err := metadata.Open(t.Context(), filepath.Join(site, "storage", metadata.Filename))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	buffer, err := spool.Open(filepath.Join(site, "storage", "default.cycbuff"))
	if err != nil {
		t.Fatal(err)
	}
	defer buffer.Close()
	record, err := db.Lookup(t.Context(), acceptedID)
	if err != nil || record.Body == nil {
		t.Fatalf("retained metadata = %+v, %v", record, err)
	}
	if !record.PostedAt.Equal(now) ||
		!reflect.DeepEqual(record.Body.Newsgroups, []string{"local.carried", "local.keep", "local.drop"}) ||
		!reflect.DeepEqual(record.Body.FiledGroups, []string{"local.carried"}) {
		t.Fatalf("unexpected crosspost metadata: %+v, %+v", record, record.Body)
	}
	raw, err := buffer.Read(record.Body.Token)
	if err != nil || !bytes.Equal(raw, []byte(relayedArticle(accepted, defaultPathIdentity))) {
		t.Fatalf("stored article = %q, %v; want the original with the site in Path %q", raw, err, accepted)
	}
	trash, err := db.Lookup(t.Context(), trashID)
	if err != nil || trash.Body != nil {
		t.Fatalf("trash metadata = %+v, %v; want history only", trash, err)
	}
	rejected, err := db.Lookup(t.Context(), tooOld)
	if err != nil || rejected.Body != nil {
		t.Fatalf("metadata of the rejected %s = %+v, %v; want history only", tooOld, rejected, err)
	}
}

func TestIHAVEStorageFailureCanRetry(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	defer stop()
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")

	db, err := sql.Open("sqlite", filepath.Join(site, "storage", metadata.Filename))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const id = "<storage-retry@example.net>"
	_, err = db.ExecContext(t.Context(), `
CREATE TRIGGER fixture_storage_failure BEFORE INSERT ON articles
BEGIN SELECT RAISE(ABORT, 'fixture temporarily cannot file article'); END`)
	if err != nil {
		t.Fatal(err)
	}
	conn, reader := dialIHAVEPeer(t, binary, site)
	defer conn.Close()
	raw := ihaveArticle(id, "local.carried", time.Now(), "", "retry this body\r\n")
	offerArticle(t, conn, reader, id, raw, 436)

	if _, err := db.ExecContext(t.Context(), "DROP TRIGGER fixture_storage_failure"); err != nil {
		t.Fatal(err)
	}
	offerArticle(t, conn, reader, id, raw, 235)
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
	conn := dialTransitTest(t, transitTestAddress(t, status, "transit implicit TLS"))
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

func offerArticle(t *testing.T, conn net.Conn, reader *bufio.Reader, id, raw string, want int) {
	t.Helper()
	sendNNTPCommand(t, conn, reader, "IHAVE "+id, 335)
	sendIHAVEBody(t, conn, reader, raw, want)
}

func sendIHAVEBody(t *testing.T, conn net.Conn, reader *bufio.Reader, raw string, want int) {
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
	expectNNTPResponse(t, reader, want)
}
