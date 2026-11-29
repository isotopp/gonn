package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gonn/internal/metadata"
	"gonn/internal/spool"
)

func TestStreamingCheckPipeline(t *testing.T) {
	binary, site, stop := startStreamingTestSite(t)
	defer stop()
	first, firstReader := dialIHAVEPeer(t, binary, site)
	defer first.Close()
	now := time.Now()
	const known = "<Known.ID@Example.NET>"
	const pending = "<Pending.ID@Example.NET>"
	const wanted = "<Wanted.ID@Example.NET>"
	offerArticle(t, first, firstReader, known, ihaveArticle(known, "local.carried", now, "", "known\r\n"), 235)
	sendNNTPCommand(t, first, firstReader, "IHAVE "+pending, 335)

	second, secondReader := dialIHAVEPeer(t, binary, site)
	defer second.Close()
	caps := getTransitCapabilities(t, second, secondReader)
	if !strings.Contains(caps, "STREAMING\r\n") {
		t.Fatalf("STREAMING missing from authenticated capabilities: %q", caps)
	}
	writeStreamingTestCommands(t, second, "MODE STREAM\r\nCHECK "+wanted+"\r\nCHECK "+pending+"\r\nCHECK "+known+"\r\n")
	expectNNTPResponse(t, secondReader, 203)
	expectStreamingResponse(t, secondReader, 238, wanted)
	expectStreamingResponse(t, secondReader, 431, pending)
	expectStreamingResponse(t, secondReader, 438, known)

	// An unsolicited TAKETHIS can race an existing reservation. A 400
	// reply closes this connection and tells the sender to retry later.
	racer, racerReader := dialIHAVEPeer(t, binary, site)
	defer racer.Close()
	writeStreamingTestCommands(t, racer, streamingTestArticle(pending,
		ihaveArticle(pending, "local.carried", now, "", "racing transfer\r\n")))
	expectNNTPResponse(t, racerReader, 400)
	if _, err := racerReader.ReadByte(); !errors.Is(err, io.EOF) {
		t.Fatalf("deferred TAKETHIS did not close the session: %v", err)
	}

	sendIHAVEBody(t, first, firstReader, "malformed\r\n", 437)
	writeStreamingTestCommands(t, second, "CHECK "+pending+"\r\n"+streamingTestArticle(pending, ihaveArticle(pending, "local.carried", now, "", "retry\r\n")))
	expectStreamingResponse(t, secondReader, 238, pending)
	expectStreamingResponse(t, secondReader, 239, pending)
	sendNNTPCommand(t, first, firstReader, "IHAVE "+pending, 435)
}

func TestStreamingTakeThisPipeline(t *testing.T) {
	binary, site, stop := startStreamingTestSite(t)
	conn, reader := dialIHAVEPeer(t, binary, site)
	defer conn.Close()
	now := time.Now()
	const accepted = "<Exact.Case@Example.NET>"
	const malformed = "<Malformed@Example.NET>"
	const oversized = "<Oversized@Example.NET>"
	const follow = "<AfterRejection@Example.NET>"
	raw := ihaveArticle(accepted, "local.carried", now, "", ".article starts with a dot\r\n")
	writeStreamingTestCommands(t, conn,
		streamingTestArticle(accepted, raw)+
			streamingTestArticle(accepted, raw)+
			streamingTestArticle(malformed, ihaveArticle("<Wrong@Example.NET>", "local.carried", now, "", "mismatched ID\r\n"))+
			streamingTestArticle("malformed-offer", raw)+
			streamingTestArticle(oversized, ihaveArticle(oversized, "local.carried", now, "", strings.Repeat("x", 129<<10)+"\r\n"))+
			streamingTestArticle(follow, ihaveArticle(follow, "local.carried", now, "", "valid after rejects\r\n")))
	expectStreamingResponse(t, reader, 239, accepted)
	expectStreamingResponse(t, reader, 439, accepted)
	expectStreamingResponse(t, reader, 439, malformed)
	expectNNTPResponse(t, reader, 501)
	expectStreamingResponse(t, reader, 439, oversized)
	expectStreamingResponse(t, reader, 239, follow)
	sendNNTPCommand(t, conn, reader, "IHAVE "+accepted, 435)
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
	stored, err := db.Lookup(t.Context(), accepted)
	if err != nil || stored.Body == nil {
		t.Fatalf("accepted transfer not filed: %+v, %v", stored, err)
	}
	if got, err := buffer.Read(stored.Body.Token); err != nil || !bytes.Equal(got, []byte(raw)) {
		t.Fatalf("stored article = %q, %v; want original %q", got, err, raw)
	}
	for _, id := range []string{malformed, oversized, "<Wrong@Example.NET>"} {
		if _, err := db.Lookup(t.Context(), id); !errors.Is(err, metadata.ErrUnknown) {
			t.Fatalf("rejected %s left history: %v", id, err)
		}
	}
}

func startStreamingTestSite(t *testing.T) (binary, site string, stop func()) {
	t.Helper()
	binary = buildControlTestBinary(t)
	site = shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop = sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.carried")
	return binary, site, stop
}

func writeStreamingTestCommands(t *testing.T, conn net.Conn, data string) {
	t.Helper()
	if _, err := fmt.Fprint(conn, data); err != nil {
		t.Fatal(err)
	}
}

func expectStreamingResponse(t *testing.T, reader *bufio.Reader, code int, id string) {
	t.Helper()
	line, err := reader.ReadString('\n')
	if want := fmt.Sprintf("%03d %s\r\n", code, id); err != nil || line != want {
		t.Fatalf("streaming response = %q, %v; want %q", line, err, want)
	}
}

func streamingTestArticle(id, raw string) string {
	var wire strings.Builder
	fmt.Fprintf(&wire, "TAKETHIS %s\r\n", id)
	for line := range strings.SplitAfterSeq(raw, "\r\n") {
		if strings.HasPrefix(line, ".") {
			wire.WriteByte('.')
		}
		wire.WriteString(line)
	}
	wire.WriteString(".\r\n")
	return wire.String()
}
