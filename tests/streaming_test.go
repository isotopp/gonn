package tests

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gonn/internal/metadata"
	"gonn/internal/spool"
)

// The reply codes of CHECK and TAKETHIS, and their order in a pipeline,
// are tested in internal/nntp. This is the end-to-end test of streaming: a
// checked and transferred article is stored byte for byte, a rejected one
// leaves no history, and the replies are timed.
func TestStreamingTakeThisPipeline(t *testing.T) {
	t.Parallel()
	binary, site, stop := startStreamingTestSite(t)
	conn, reader := dialIHAVEPeer(t, binary, site)
	defer conn.Close()
	now := time.Now()
	const accepted = "<Exact.Case@Example.NET>"
	const mismatched = "<Mismatched@Example.NET>"
	const offered = "<Offered@Example.NET>"
	raw := ihaveArticle(accepted, "local.carried", now, "", ".article starts with a dot\r\n")
	writeStreamingTestCommands(t, conn, "MODE STREAM\r\nCHECK "+accepted+"\r\n"+
		streamingTestArticle(accepted, raw)+
		streamingTestArticle(mismatched, ihaveArticle("<Wrong@Example.NET>", "local.carried", now, "", "mismatched ID\r\n")))
	expectNNTPResponse(t, reader, 203)
	expectStreamingResponse(t, reader, 238, accepted)
	expectStreamingResponse(t, reader, 239, accepted)
	expectStreamingResponse(t, reader, 439, mismatched)
	offerArticle(t, conn, reader, offered, ihaveArticle(offered, "local.carried", now, "", "offered\r\n"), 235)

	// Every reply to a transferred article or a CHECK is timed; the IHAVE
	// offer replies (335, 435) are not.
	metrics := controlTestCommand(t, binary, site, true, "stats")
	for _, line := range []string{"transit ihave reply", "transit check reply", "transit takethis reply"} {
		if !strings.Contains(metrics, "\n"+line+" p50: ") || strings.Contains(metrics, "\n"+line+" p50: none") {
			t.Errorf("stats lack a measured %q:\n%s", line, metrics)
		}
	}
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
	stored, err := db.Lookup(t.Context(), accepted)
	if err != nil || stored.Body == nil {
		t.Fatalf("accepted transfer not filed: %+v, %v", stored, err)
	}
	if got, err := buffer.Read(stored.Body.Token); err != nil || !bytes.Equal(got, []byte(relayedArticle(raw, defaultPathIdentity))) {
		t.Fatalf("stored article = %q, %v; want the original with the site in Path %q", got, err, raw)
	}
	for _, id := range []string{mismatched, "<Wrong@Example.NET>"} {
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
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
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
