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

	"gonn/internal/nntpwire"
)

func TestOutboundStreamingCorrelatesPipelineResponses(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)

	const accepted = "<Accepted.State@Example.NET>"
	const awaiting = "<Awaiting.State@Example.NET>"
	const refused = "<Refused.State@Example.NET>"
	const deferred = "<Deferred.State@Example.NET>"
	ordered := []string{awaiting, refused, accepted, deferred}
	now := time.Now()
	bodies := make(map[string]string, len(ordered))
	for _, id := range ordered {
		bodies[id] = ihaveArticle(id, "local.carried,local.other", now, "Distribution: local\r\nXref: upstream local.carried:1\r\n",
			".leading dot\r\n..double dot\r\n")
	}

	sessions := 0 // The fixture serves one connection at a time.
	verified := make(chan error, 2)
	fixture := newDownstreamWireFixture(t, false, func(_ downstreamFixture, conn net.Conn, reader *bufio.Reader) {
		sessions++
		switch sessions {
		case 1:
			verified <- firstStreamingTestSession(conn, reader, ordered, bodies)
		case 2:
			verified <- retryStreamingTestSession(conn, reader, awaiting, deferred)
		}
	})

	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.carried")
	setDownstream(t, binary, site, "127.0.0.1:1", "--tls-ca", fixture.ca)
	subscribeDownstream(t, binary, site)
	upstream, reader := dialIHAVEPeer(t, binary, site)
	defer upstream.Close()
	for i := len(ordered) - 1; i >= 0; i-- {
		id := ordered[i]
		offerArticle(t, upstream, reader, id, bodies[id], 235)
	}
	setDownstream(t, binary, site, fixture.address)

	for _, step := range []string{"reordered streaming replies", "retry after uncorrelated response"} {
		select {
		case err := <-verified:
			if err != nil {
				t.Fatalf("%s: %v", step, err)
			}
		case <-time.After(daemonGuard()):
			t.Fatalf("no downstream result for %s", step)
		}
	}
}

func TestOutboundStreamingUsesLegacyModeProbe(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	const id = "<legacy-streaming@example.net>"
	verified := make(chan error, 1)
	fixture := newDownstreamWireFixture(t, false, func(_ downstreamFixture, conn net.Conn, reader *bufio.Reader) {
		verified <- legacyStreamingTestSession(conn, reader, id)
	})
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.carried")
	setDownstream(t, binary, site, fixture.address, "--tls-ca", fixture.ca)
	subscribeDownstream(t, binary, site)
	upstream, reader := dialIHAVEPeer(t, binary, site)
	defer upstream.Close()
	offerArticle(t, upstream, reader, id, ihaveArticle(id, "local.carried", time.Now(), "", "fixture\r\n"), 235)

	select {
	case err := <-verified:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(daemonGuard()):
		t.Fatal("legacy streaming did not complete")
	}
	waitDownstreamQueueEmpty(t, site)
}

func legacyStreamingTestSession(conn net.Conn, reader *bufio.Reader, id string) error {
	if err := expectStreamingFixtureCommand(reader, "CAPABILITIES"); err != nil {
		return err
	}
	if _, err := io.WriteString(conn, "500 Unsupported\r\n"); err != nil {
		return err
	}
	if err := expectStreamingFixtureCommand(reader, "MODE STREAM"); err != nil {
		return err
	}
	if _, err := io.WriteString(conn, "203 Streaming permitted\r\n"); err != nil {
		return err
	}
	if err := expectStreamingFixtureCommand(reader, "CHECK "+id); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(conn, "238 %s\r\n", id); err != nil {
		return err
	}
	if err := expectStreamingFixtureCommand(reader, "TAKETHIS "+id); err != nil {
		return err
	}
	if _, err := nntpwire.ReadArticle(reader, 128<<10); err != nil {
		return err
	}
	_, err := fmt.Fprintf(conn, "439 %s\r\n", id)
	return err
}

func firstStreamingTestSession(conn net.Conn, reader *bufio.Reader, ids []string, bodies map[string]string) error {
	if err := advertiseStreaming(conn, reader); err != nil {
		return err
	}
	for _, id := range ids {
		if err := expectStreamingFixtureCommand(reader, "CHECK "+id); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(conn, "431 %s\r\n238 %s\r\n438 %s\r\n238 %s\r\n", ids[3], ids[2], ids[1], ids[0]); err != nil {
		return err
	}
	// Transfers follow the order of the 238 replies, not of the CHECKs.
	wanted := map[string]bool{ids[0]: true, ids[2]: true}
	for range len(wanted) {
		line, err := reader.ReadString('\n')
		if err != nil {
			return err
		}
		command, id := nntpwire.SplitToken(strings.TrimSuffix(line, "\r\n"))
		if command != "TAKETHIS" || !wanted[id] {
			return fmt.Errorf("received %q, expected TAKETHIS for %s or %s", line, ids[0], ids[2])
		}
		delete(wanted, id)
		body, err := nntpwire.ReadArticle(reader, 128<<10)
		if err != nil {
			return err
		}
		want := strings.Replace(bodies[id], "Path: ", "Path: gonn!", 1)
		want = strings.Replace(want, "Xref: upstream local.carried:1\r\n", "", 1)
		if !bytes.Equal(body, []byte(want)) {
			return fmt.Errorf("streamed bytes changed for %s: got %q, want %q", id, body, want)
		}
	}
	// The first reply settles the second body. The next reply changes the
	// case of the pending ID and cannot settle its exact recorded identity.
	_, err := fmt.Fprintf(conn, "239 %s accepted\r\n239 %s\r\n", ids[2], strings.ToLower(ids[0]))
	return err
}

func retryStreamingTestSession(conn net.Conn, reader *bufio.Reader, awaiting, deferred string) error {
	if err := advertiseStreaming(conn, reader); err != nil {
		return err
	}
	if err := expectStreamingFixtureCommand(reader, "CHECK "+awaiting); err != nil {
		return err
	}
	if err := expectStreamingFixtureCommand(reader, "CHECK "+deferred); err != nil {
		return err
	}
	_, err := fmt.Fprintf(conn, "431 %s\r\n431 %s\r\n", deferred, awaiting)
	return err
}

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
				if _, err = nntpwire.ReadArticle(reader, 128<<10); err == nil {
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
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.carried")
	setDownstream(t, binary, site, fixture.address, "--tls-ca", fixture.ca)
	subscribeDownstream(t, binary, site)
	upstream, reader := dialIHAVEPeer(t, binary, site)
	defer upstream.Close()

	now := time.Now()
	for i := range 3 {
		id := fmt.Sprintf("<Kept.%d@Example.NET>", i)
		offerArticle(t, upstream, reader, id, ihaveArticle(id, "local.carried", now, "", "body\r\n"), 235)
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
