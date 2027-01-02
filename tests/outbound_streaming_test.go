package tests

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/nntpwire"
)

func advertiseStreaming(conn net.Conn, reader *bufio.Reader) error {
	if err := expectStreamingFixtureCommand(reader, "CAPABILITIES"); err != nil {
		return err
	}
	_, err := io.WriteString(conn, "101 Capabilities\r\nVERSION 2\r\nstreaming\r\nIHAVE\r\n.\r\n")
	return err
}

func expectStreamingFixtureCommand(reader *bufio.Reader, want string) error {
	line, err := reader.ReadString('\n')
	if err != nil {
		return fmt.Errorf("read %s: %w", want, err)
	}
	if line != want+"\r\n" {
		return fmt.Errorf("received %q, expected %q", line, want)
	}
	return nil
}

func TestOutboundStreamingKeepsConnectionOpen(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)

	var sessions atomic.Int32
	checked := make(chan time.Time, 8)
	streamed := make(chan []byte, 8)
	fixture := newDownstreamWireFixture(t, false, func(_ downstreamFixture, conn net.Conn, reader *bufio.Reader) {
		sessions.Add(1)
		if err := advertiseStreaming(conn, reader); err != nil {
			return
		}
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			command, id := nntpwire.SplitToken(strings.TrimSuffix(line, "\r\n"))
			switch command {
			case "CHECK":
				checked <- time.Now()
				_, err = fmt.Fprintf(conn, "238 %s\r\n", id)
			case "TAKETHIS":
				var body []byte
				if body, err = nntpwire.ReadArticle(reader, 128<<10); err == nil {
					streamed <- body
					_, err = fmt.Fprintf(conn, "239 %s\r\n", id)
				}
			default:
				return
			}
			if err != nil {
				return
			}
		}
	})

	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
	setDownstream(t, binary, site, fixture.address, "--tls-ca", fixture.ca)
	subscribeDownstream(t, binary, site)
	upstream, reader := dialIHAVEPeer(t, binary, site)
	defer upstream.Close()

	now := time.Now()
	for i := range 3 {
		id := fmt.Sprintf("<Kept.%d@Example.NET>", i)
		// The internal/outbound package tests cover the reply state
		// machine; this checks the bytes the daemon streams end to end:
		// its Path identity added, the Xref dropped, dot-stuffing undone.
		const xref = "Xref: upstream local.carried:1\r\n"
		raw := ihaveArticle(id, "local.carried", now, "Distribution: local\r\n"+xref, ".leading dot\r\n..double dot\r\n")
		offerArticle(t, upstream, reader, id, raw, 235)
		began := time.Now()
		var offered time.Time
		select {
		case offered = <-checked:
		case <-time.After(daemonGuard()):
			t.Fatalf("article %d was not offered downstream", i)
		}
		// Arrivals wake the delivery worker instead of waiting for a poll.
		// The bound is below the worker's poll of 500 ms, so it does not
		// stretch; it times only the wake-up and the offer, not the queue's
		// commit and sync that follow.
		if waited := offered.Sub(began); i > 0 && waited > 400*time.Millisecond {
			t.Errorf("article %d took %v to be offered downstream", i, waited)
		}
		// Sent as stored, with the site in Path once.
		want := strings.Replace(relayedArticle(raw, defaultPathIdentity), xref, "", 1)
		select {
		case body := <-streamed:
			if !bytes.Equal(body, []byte(want)) {
				t.Fatalf("streamed bytes of article %d = %q, want %q", i, body, want)
			}
		case <-time.After(daemonGuard()):
			t.Fatalf("article %d was not streamed downstream", i)
		}
		waitDownstreamQueueEmpty(t, site)
	}
	if got := sessions.Load(); got != 1 {
		t.Fatalf("delivered over %d downstream sessions, want 1", got)
	}

	// Offering a known article again is counted as refused.
	sendNNTPCommand(t, upstream, reader, "IHAVE <Kept.0@Example.NET>", 435)
	stats := controlTestCommand(t, binary, site, true, "stats")
	for _, want := range []string{
		"\narticles accepted: 3\n", "\narticles refused: 1\n", "\narticles rejected: 0\n",
		"\noutbound down accepted: 3\n", "\noutbound down refused: 0\n", "\noutbound down waiting: 0\n",
		"\nfiling batch items: 3\n",
		"\noutbound down ihave round trip p50: none\n",
	} {
		if !strings.Contains(stats, want) {
			t.Errorf("stats lack %q:\n%s", strings.TrimSpace(want), stats)
		}
	}
	// The streaming downstream's round trips and the inbound IHAVE replies
	// are timed.
	for _, line := range []string{
		"\noutbound down check round trip p50: ", "\noutbound down takethis round trip p99: ",
		"\ntransit ihave reply p50: ",
	} {
		if !strings.Contains(stats, line) || strings.Contains(stats, line+"none") {
			t.Errorf("stats lack a measured %q:\n%s", strings.TrimSpace(line), stats)
		}
	}
}
