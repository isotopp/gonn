package tests

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gonn/internal/admission"
	"gonn/internal/metadata"
	"gonn/internal/nntpwire"
	"gonn/internal/outbound"
	"gonn/internal/peerflow"
	"gonn/internal/peers"
	"gonn/internal/queue"
	"gonn/internal/site"
	"gonn/internal/sitefile"
	"gonn/internal/spool"
	"gonn/internal/storage"
)

func TestOutboundRetryIsolationAndRetention(t *testing.T) {
	t.Parallel()
	for _, slowStreams := range []bool{true, false} {
		label := "deferred IHAVE"
		if slowStreams {
			label = "deferred STREAMING"
		}
		t.Run(label, func(t *testing.T) {
			testOutboundRetryIsolationAndRetention(t, slowStreams)
		})
	}
}

func testOutboundRetryIsolationAndRetention(t *testing.T, slowStreams bool) {
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stopBootstrap := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stopBootstrap)
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")

	base := time.Now().UTC().Truncate(time.Second)
	const recent = "<newest-eligible@example.net>"
	const older = "<older-eligible@example.net>"
	const stale = "<expires-offline@example.net>"
	all := []string{recent, older, stale}
	surviving := []string{recent, older}
	in, reader := dialIHAVEPeer(t, binary, site)
	defer in.Close()
	for _, id := range all {
		offerArticle(t, in, reader, id, ihaveArticle(id, "local.carried", base, "", "fixture\r\n"), 235)
	}
	stopBootstrap()

	var available atomic.Bool
	healthyDone, slowDone := make(chan error, 2), make(chan error, 2)
	healthy := newDownstreamWireFixture(t, false, func(_ downstreamFixture, conn net.Conn, reader *bufio.Reader) {
		recordRetryFixture(healthyDone, retryFixtureSession(conn, reader, !slowStreams, all, false, false))
	})
	slow := newDownstreamWireFixture(t, false, func(_ downstreamFixture, conn net.Conn, reader *bufio.Reader) {
		if available.Load() {
			recordRetryFixture(slowDone, retryFixtureSession(conn, reader, slowStreams, surviving, false, true))
			return
		}
		recordRetryFixture(slowDone, retryFixtureSession(conn, reader, slowStreams, all, true, false))
	})
	agreement := func(remote downstreamFixture) *peers.Outbound {
		return &peers.Outbound{
			Address: remote.address, TLSCA: remote.ca, Username: "remote-login",
			Password: "fixture-outbound", QueueWindow: time.Hour,
		}
	}
	server := retryTestServer(t, site, []peers.Peer{
		{Name: "healthy", Outbound: agreement(healthy)}, {Name: "slow", Outbound: agreement(slow)},
	})
	for _, name := range []string{"healthy", "slow"} {
		dir := filepath.Join(site, "peers", name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		store, err := server.outbound.Queue(t.Context(), name)
		if err != nil {
			t.Fatal(err)
		}
		for i, age := range []time.Duration{5 * time.Minute, 20 * time.Minute, 59 * time.Minute} {
			if err := store.Enqueue(t.Context(), all[i], base.Add(-age), time.Time{}); err != nil {
				t.Fatal(err)
			}
		}
	}

	// The clock stands still until the slow peer is available, then runs on
	// from two minutes later. It must run: the service sets a peer's backoff
	// after it defers the entries, and may read the clock after the jump.
	started := time.Now()
	now := func() time.Time {
		if available.Load() {
			return base.Add(2*time.Minute + time.Since(started))
		}
		return base
	}
	// Pacing: the service looks at its queues on each tick, with the
	// clock now gives it.
	ticks := time.NewTicker(10 * time.Millisecond)
	defer ticks.Stop()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		server.outbound.Run(ctx, now, ticks.C)
	}()
	defer func() {
		cancel()
		<-done
	}()

	expectRetryFixture(t, slowDone, "deferred peer")
	expectRetryFixture(t, healthyDone, "healthy peer")
	waitRetryQueue(t, server, "healthy", base, 0, 0)
	waitRetryQueue(t, server, "slow", base, 3, 0)
	available.Store(true)
	expectRetryFixture(t, slowDone, "resumed peer with one expired entry")
	waitRetryQueue(t, server, "slow", now(), 0, 0)
}

// retryTestDaemon holds the services of a daemon, wired as the daemon
// wires them, without its listeners or control socket. Tests drive the
// services in process through it.
type retryTestDaemon struct {
	history   articleStore
	controls  *metadata.Store
	storage   *storage.Manager
	outbound  *outbound.Service
	admission *admission.Service
}

func retryTestServer(t *testing.T, siteDir string, entries []peers.Peer) *retryTestDaemon {
	t.Helper()
	cfg, err := site.Read(siteDir)
	if err != nil {
		t.Fatal(err)
	}
	history := openArticles(t, siteDir)
	controls, err := metadata.Open(t.Context(), filepath.Join(sitefile.Path(siteDir, cfg.Paths.Storage), metadata.Filename))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controls.Close() })
	storageManager, err := storage.Open(siteDir, sitefile.Path(siteDir, cfg.Paths.Storage), spool.Options{}, history)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = storageManager.Close() })
	registry, err := peers.NewRegistry(entries)
	if err != nil {
		t.Fatal(err)
	}
	server := &retryTestDaemon{history: history, controls: controls, storage: storageManager}
	flow := peerflow.New(registry)
	server.outbound = outbound.New(outbound.Options{
		Site: siteDir, QueueRoot: sitefile.Path(siteDir, cfg.Paths.Peers), QueueOptions: queue.Options{},
		StreamWindow: site.Runtime{}.StreamWindow(), Flow: flow, History: history, Storage: storageManager,
		Settings: outbound.Settings{Registry: registry, TransitEnabled: cfg.Transit.Enabled},
	})
	t.Cleanup(func() { _ = server.outbound.Close() })
	server.admission = admission.New(admission.Options{
		Site: siteDir, History: history, Controls: controls, Storage: storageManager, Delivery: server.outbound, Articles: cfg.Articles,
	})
	return server
}

func retryFixtureSession(conn net.Conn, reader *bufio.Reader, streams bool, ids []string, deferAll, refuseLast bool) error {
	if streams {
		if err := advertiseStreaming(conn, reader); err != nil {
			return err
		}
		for _, id := range ids {
			if err := expectStreamingFixtureCommand(reader, "CHECK "+id); err != nil {
				return err
			}
		}
		code := 238
		if deferAll {
			code = 431
		}
		for _, id := range ids {
			if _, err := fmt.Fprintf(conn, "%d %s fixture response\r\n", code, id); err != nil {
				return err
			}
		}
		if deferAll {
			return nil
		}
		for i, id := range ids {
			if err := expectStreamingFixtureCommand(reader, "TAKETHIS "+id); err != nil {
				return err
			}
			if _, err := nntpwire.ReadArticle(reader, 128<<10); err != nil {
				return err
			}
			code := 239
			if refuseLast && i == len(ids)-1 {
				code = 439
			}
			if _, err := fmt.Fprintf(conn, "%d %s fixture response\r\n", code, id); err != nil {
				return err
			}
		}
		return nil
	}

	if err := expectStreamingFixtureCommand(reader, "CAPABILITIES"); err != nil {
		return err
	}
	if _, err := io.WriteString(conn, "101 Capabilities\r\nVERSION 2\r\nIHAVE\r\n.\r\n"); err != nil {
		return err
	}
	for i, id := range ids {
		if err := expectStreamingFixtureCommand(reader, "IHAVE "+id); err != nil {
			return err
		}
		if deferAll {
			if _, err := io.WriteString(conn, "436 Temporary fixture deferral\r\n"); err != nil {
				return err
			}
			continue
		}
		if _, err := io.WriteString(conn, "335 Send article\r\n"); err != nil {
			return err
		}
		if _, err := nntpwire.ReadArticle(reader, 128<<10); err != nil {
			return err
		}
		code := 235
		if refuseLast && i == len(ids)-1 {
			code = 437
		}
		if _, err := fmt.Fprintf(conn, "%d Fixture response\r\n", code); err != nil {
			return err
		}
	}
	return nil
}

func recordRetryFixture(result chan<- error, err error) {
	select {
	case result <- err:
	default:
	}
}

func expectRetryFixture(t *testing.T, result <-chan error, description string) {
	t.Helper()
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("%s: %v", description, err)
		}
	case <-time.After(daemonGuard()):
		t.Fatalf("no delivery result from %s", description)
	}
}

func waitRetryQueue(t *testing.T, server *retryTestDaemon, name string, now time.Time, count, eligible int) {
	t.Helper()
	store, err := server.outbound.ExistingQueue(t.Context(), name)
	if err != nil || store == nil {
		t.Fatalf("open queue for %s: %v", name, err)
	}
	waitUntil(t, fmt.Sprintf("queue %s to settle to %d pending and %d eligible entries", name, count, eligible), func() (bool, any) {
		entries, err := store.Newest(t.Context(), time.Time{}, 10)
		if err != nil {
			t.Fatal(err)
		}
		ready, err := store.NewestEligible(t.Context(), time.Time{}, now, 10)
		if err != nil {
			t.Fatal(err)
		}
		return len(entries) == count && len(ready) == eligible, fmt.Sprintf("%d pending, %d eligible", len(entries), len(ready))
	})
}
