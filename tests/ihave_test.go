package tests

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"database/sql"
	"errors"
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
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.carried")
	conn, reader := dialIHAVEPeer(t, binary, site)
	defer conn.Close()

	sendNNTPCommand(t, conn, reader, "CAPABILITIES UNKNOWN-KEYWORD", 101)
	var caps []string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if line == ".\r\n" {
			break
		}
		caps = append(caps, line)
	}
	if !strings.Contains(strings.Join(caps, ""), "IHAVE\r\n") {
		t.Fatalf("IHAVE capability missing in %q", caps)
	}
	sendNNTPCommand(t, conn, reader, "CAPABILITIES foo bar", 501)

	const acceptedID = "<Exact.Case@Example.NET>"
	now := time.Now().UTC().Truncate(time.Second)
	old := now.AddDate(0, 0, -91)
	accepted := ihaveArticle(acceptedID, "local.carried,\r\n local.keep, local.drop", old, "Injection-Date: "+now.Format(time.RFC1123Z)+"\r\n", ".one leading dot\r\n..two leading dots\r\n")
	offerArticle(t, conn, reader, acceptedID, accepted, 235)
	sendNNTPCommand(t, conn, reader, "IHAVE "+acceptedID, 435)
	sendNNTPCommand(t, conn, reader, "IHAVE <invalid-id>", 501)

	const trashID = "<trash@Example.NET>"
	offerArticle(t, conn, reader, trashID, ihaveArticle(trashID, "local.carried,local.drop", now, "", "discard this body\r\n"), 235)
	sendNNTPCommand(t, conn, reader, "IHAVE "+trashID, 435)

	rejected := map[string]string{
		"<malformed@Example.NET>": "Message-ID: <malformed@Example.NET>\r\n\r\nmalformed\r\n",
		"<mismatch@Example.NET>":  ihaveArticle("<different@Example.NET>", "local.carried", now, "", "wrong id\r\n"),
		"<too-large@Example.NET>": ihaveArticle("<too-large@Example.NET>", "local.carried", now, "", strings.Repeat("a", 128<<10)+"\r\n"),
		"<too-old@Example.NET>":   ihaveArticle("<too-old@Example.NET>", "local.carried", old, "", "old\r\n"),
		"<uncarried@Example.NET>": ihaveArticle("<uncarried@Example.NET>", "local.uncarried", now, "", "uncarried\r\n"),
	}
	for id, raw := range rejected {
		offerArticle(t, conn, reader, id, raw, 437)
	}
	sendNNTPCommand(t, conn, reader, "QUIT", 205)
	stop()

	db, err := metadata.Open(t.Context(), filepath.Join(site, "storage", "metadata.sqlite"))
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
	if err != nil || !bytes.Equal(raw, []byte(accepted)) {
		t.Fatalf("stored article = %q, %v; want original %q", raw, err, accepted)
	}
	trash, err := db.Lookup(t.Context(), trashID)
	if err != nil || trash.Body != nil {
		t.Fatalf("trash metadata = %+v, %v; want history only", trash, err)
	}
	for id := range rejected {
		if _, err := db.Lookup(t.Context(), id); !errors.Is(err, metadata.ErrUnknown) {
			t.Fatalf("rejected %s left history: %v", id, err)
		}
	}
}

func TestIHAVEConcurrentOfferCanRetry(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	defer stop()
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.carried")
	first, firstReader := dialIHAVEPeer(t, binary, site)
	defer first.Close()
	second, secondReader := dialIHAVEPeer(t, binary, site)
	defer second.Close()

	const id = "<in-flight@example.net>"
	sendNNTPCommand(t, first, firstReader, "IHAVE "+id, 335)
	sendNNTPCommand(t, second, secondReader, "IHAVE "+id, 436)
	// Reject the first body, releasing its reservation before the response.
	sendIHAVEBody(t, first, firstReader, "malformed\r\n", 437)

	offerArticle(t, second, secondReader, id, ihaveArticle(id, "local.carried", time.Now(), "", "retry\r\n"), 235)
	sendNNTPCommand(t, first, firstReader, "IHAVE "+id, 435)
}

func TestIHAVEStorageFailureCanRetry(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	defer stop()
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.carried")

	db, err := sql.Open("sqlite", filepath.Join(site, "storage", "metadata.sqlite"))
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
