package tests

import (
	"bufio"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/nntpwire"
)

func TestPeerPauseOutboundAndPurgeOnlyWaiting(t *testing.T) {
	t.Parallel()
	t.Run("IHAVE", func(t *testing.T) { testPeerPauseOutboundAndPurgeOnlyWaiting(t, false) })
	t.Run("streaming", func(t *testing.T) { testPeerPauseOutboundAndPurgeOnlyWaiting(t, true) })
}

func testPeerPauseOutboundAndPurgeOnlyWaiting(t *testing.T, streaming bool) {
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	const active = "<in-flight@example.net>"
	const newWork = "<new-after-resume@example.net>"
	offered := make(chan string, 4)
	finished := make(chan error, 4)
	release := make(chan struct{})
	var releaseOnce sync.Once
	allowFinish := func() { releaseOnce.Do(func() { close(release) }) }
	defer allowFinish()
	fixture := newDownstreamWireFixture(t, false, func(_ downstreamFixture, conn net.Conn, reader *bufio.Reader) {
		sessionErr := func() error {
			if streaming {
				return peerFlowStreamingSession(conn, reader, active, offered, release)
			}
			if err := expectStreamingFixtureCommand(reader, "CAPABILITIES"); err != nil {
				return err
			}
			if _, err := io.WriteString(conn, "101 Capabilities\r\nVERSION 2\r\nIHAVE\r\n.\r\n"); err != nil {
				return err
			}
			line, err := reader.ReadString('\n')
			if err != nil {
				return err
			}
			id, found := strings.CutPrefix(strings.TrimSuffix(line, "\r\n"), "IHAVE ")
			if !found {
				return fmt.Errorf("unexpected downstream command %q", line)
			}
			offered <- id
			if id == active {
				select {
				case <-release:
				case <-time.After(daemonGuard()):
					return errors.New("test did not release the in-flight transfer")
				}
			}
			if _, err := io.WriteString(conn, "335 Send article\r\n"); err != nil {
				return err
			}
			if _, err := nntpwire.ReadArticle(reader, 128<<10); err != nil {
				return err
			}
			if _, err := io.WriteString(conn, "235 Transferred\r\n"); err != nil {
				return err
			}
			if id == active {
				if line, err := reader.ReadString('\n'); !errors.Is(err, io.EOF) {
					return fmt.Errorf("paused connection stayed open or received work %q: %v", line, err)
				}
			}
			return nil
		}()
		finished <- sessionErr
	})
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, site)
	configureBidirectionalInbound(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
	setDownstream(t, binary, site, fixture.address, "--tls-ca", fixture.ca)
	subscribeDownstream(t, binary, site)

	up, upReader := dialIHAVEPeer(t, binary, site)
	defer up.Close()
	send := func(id string) {
		t.Helper()
		offerArticle(t, up, upReader, id, ihaveArticle(id, "local.carried", time.Now(), "", "fixture\r\n"), 235)
	}
	send(active)
	expectPeerFlowOffer(t, offered, active)
	controlTestCommand(t, binary, site, true, "peer", "pause", "down", "outbound")
	expectPeerFlowStatus(t, binary, site, "inbound: active", "outbound: paused", "outbound connections: 1 open, at most 4", "outbound in flight: 1")

	down, downReader := dialPeerFlowInbound(t, binary, site, 281)
	defer down.Close()
	const inward = "<during-outbound-pause@example.net>"
	offerArticle(t, down, downReader, inward, ihaveArticle(inward, "local.carried", time.Now(), "", "inbound works\r\n"), 235)
	send("<first-waiting@example.net>")
	send("<second-waiting@example.net>")
	expectPeerFlowStatus(t, binary, site, "outbound queue: 2 waiting", "outbound in flight: 1")
	if out := controlTestCommand(t, binary, site, true, "peer", "purge", "down"); !strings.Contains(out, "2 waiting") {
		t.Fatalf("purge did not count two waiting IDs: %q", out)
	}
	expectPeerFlowStatus(t, binary, site, "outbound queue: 0 waiting", "outbound in flight: 1")

	allowFinish()
	expectRetryFixture(t, finished, "in-flight transfer")
	expectPeerFlowStatus(t, binary, site, "outbound connections: 0 open, at most 4")
	controlTestCommand(t, binary, site, true, "peer", "resume", "down", "outbound")
	send(newWork)
	expectPeerFlowOffer(t, offered, newWork)
	expectRetryFixture(t, finished, "new outbound transfer")
	waitDownstreamQueueEmpty(t, site)
}

func peerFlowStreamingSession(conn net.Conn, reader *bufio.Reader, active string, offers chan<- string, release <-chan struct{}) error {
	if err := advertiseStreaming(conn, reader); err != nil {
		return err
	}
	line, err := reader.ReadString('\n')
	if err != nil {
		return err
	}
	id, ok := strings.CutPrefix(strings.TrimSuffix(line, "\r\n"), "CHECK ")
	if !ok {
		return fmt.Errorf("unexpected downstream command %q", line)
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
	offers <- id
	if id == active {
		select {
		case <-release:
		case <-time.After(daemonGuard()):
			return errors.New("test did not release the in-flight streaming transfer")
		}
	}
	if _, err := fmt.Fprintf(conn, "239 %s\r\n", id); err != nil {
		return err
	}
	if id == active {
		if line, err := reader.ReadString('\n'); !errors.Is(err, io.EOF) {
			return fmt.Errorf("paused streaming connection stayed open or received work %q: %v", line, err)
		}
	}
	return nil
}

func TestPeerPauseInboundLetsActiveArticleFinish(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureBidirectionalInbound(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")

	const id = "<active-inbound@example.net>"
	in, reader := dialPeerFlowInbound(t, binary, site, 281)
	defer in.Close()
	sendNNTPCommand(t, in, reader, "IHAVE "+id, 335)
	controlTestCommand(t, binary, site, true, "peer", "pause", "down")
	expectPeerFlowStatus(t, binary, site, "inbound: paused")
	sendIHAVEBody(t, in, reader, ihaveArticle(id, "local.carried", time.Now(), "", "accepted during pause\r\n"), 235)
	if line, err := reader.ReadString('\n'); !errors.Is(err, io.EOF) {
		t.Fatalf("paused session did not close after transfer: %q, %v", line, err)
	}

	// A paused peer's login is refused with 400; internal/nntp tests that.
	controlTestCommand(t, binary, site, true, "reload")
	expectPeerFlowStatus(t, binary, site, "inbound: paused")
	controlTestCommand(t, binary, site, true, "peer", "resume", "down")
	expectPeerFlowStatus(t, binary, site, "inbound: active")
	resumed, resumedReader := dialPeerFlowInbound(t, binary, site, 281)
	defer resumed.Close()
	sendNNTPCommand(t, resumed, resumedReader, "IHAVE "+id, 435)
	const next = "<after-inbound-resume@example.net>"
	offerArticle(t, resumed, resumedReader, next, ihaveArticle(next, "local.carried", time.Now(), "", "resumed\r\n"), 235)

	// A reload without a change leaves the session alone, and a new login ends it.
	controlTestCommand(t, binary, site, true, "reload")
	sendNNTPCommand(t, resumed, resumedReader, "IHAVE "+next, 435)
	configureBidirectionalInbound(t, binary, site)
	if line, err := resumedReader.ReadString('\n'); !errors.Is(err, io.EOF) {
		t.Fatalf("a session of the old login did not close: %q, %v", line, err)
	}
}

// A pause ends with its agreement: a direction that was paused, removed and
// set up again transfers articles without gonn peer resume, and the pause of
// the other direction stays.
func TestAPausedDirectionStartsAfreshWhenSetUpAgain(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	fixture := newDownstreamFixture(t, false, nil)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, site)
	configureBidirectionalInbound(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
	setDownstream(t, binary, site, fixture.address, "--tls-ca", fixture.ca)
	subscribeDownstream(t, binary, site)
	controlTestCommand(t, binary, site, true, "peer", "pause", "down")

	controlTestCommand(t, binary, site, true, "peer", "outbound", "remove", "down")
	expectPeerFlowStatus(t, binary, site, "inbound: paused", "outbound: disabled")
	controlTestCommand(t, binary, site, true, "reload")
	setDownstream(t, binary, site, fixture.address, "--tls-ca", fixture.ca)
	expectPeerFlowStatus(t, binary, site, "inbound: paused", "outbound: active")
	up, upReader := dialIHAVEPeer(t, binary, site)
	defer up.Close()
	const outward = "<sent-after-a-new-start@example.net>"
	offerArticle(t, up, upReader, outward, ihaveArticle(outward, "local.carried", time.Now(), "", "fixture\r\n"), 235)
	if event := fixture.receive(t); event.kind != "article" || event.id != outward {
		t.Fatalf("downstream observation = %+v; want %s", event, outward)
	}

	controlTestCommand(t, binary, site, true, "peer", "pause", "down", "outbound")
	controlTestCommand(t, binary, site, true, "peer", "inbound", "remove", "down")
	configureBidirectionalInbound(t, binary, site)
	expectPeerFlowStatus(t, binary, site, "inbound: active", "outbound: paused")
	down, downReader := dialPeerFlowInbound(t, binary, site, 281)
	defer down.Close()
	const inward = "<received-after-a-new-start@example.net>"
	offerArticle(t, down, downReader, inward, ihaveArticle(inward, "local.carried", time.Now(), "", "fixture\r\n"), 235)
}

func configureBidirectionalInbound(t *testing.T, binary, site string) {
	t.Helper()
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-downstream-inbound\n"), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, true, "peer", "inbound", "set", "down", "down-inbound", "--password-file", secret)
}

func dialPeerFlowInbound(t *testing.T, binary, site string, want int) (net.Conn, *bufio.Reader) {
	t.Helper()
	status := controlTestCommand(t, binary, site, true, "stats")
	raw := dialTransitTest(t, transitTestAddress(t, status, "NNTP implicit TLS"))
	conn := tls.Client(raw, transitTestCertificate(t, site))
	if err := conn.Handshake(); err != nil {
		raw.Close()
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	expectNNTPResponse(t, reader, 201)
	sendNNTPCommand(t, conn, reader, "AUTHINFO USER down-inbound", 381)
	sendNNTPCommand(t, conn, reader, "AUTHINFO PASS fixture-downstream-inbound", want)
	return conn, reader
}

func expectPeerFlowOffer(t *testing.T, offers <-chan string, want string) {
	t.Helper()
	select {
	case id := <-offers:
		if id != want {
			t.Fatalf("unexpected outbound offer %q, want %q", id, want)
		}
	case <-time.After(daemonGuard()):
		t.Fatalf("no downstream offer for %q", want)
	}
}

// expectPeerFlowStatus waits until gonn peer status shows every snippet.
// The queue appends after an article's reply, so its count can lag.
func expectPeerFlowStatus(t *testing.T, binary, site string, snippets ...string) {
	t.Helper()
	waitUntil(t, fmt.Sprintf("peer status with %q", snippets), func() (bool, any) {
		status := controlTestCommand(t, binary, site, true, "peer", "status", "down")
		for _, snippet := range snippets {
			if !strings.Contains(status, snippet) {
				return false, status
			}
		}
		return true, nil
	})
}
