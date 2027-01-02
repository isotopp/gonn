package outbound_test

import (
	"bytes"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/nntpwire"
	"github.com/isotopp/gonn/internal/peers"
)

// market plays a downstream that takes every article over as many sessions
// as the client opens, and records which session was offered what. It
// answers no offer until release, so a test can hold transfers open.
type market struct {
	streams bool
	// breaks, if set, is asked before the reply to each command whether the
	// session drops.
	breaks func(command string) bool
	// bad, if set, is an article at whose offer the session drops, or with badBody
	// when its body has come. others is how many other articles there are, and
	// stalls counts the sessions that the bad one ended before they took any,
	// although some were missing when they began.
	bad     string
	badBody bool
	others  int
	stalls  int
	// slow, if set, holds the second session until it is closed.
	slow chan struct{}

	mu       sync.Mutex
	changed  chan struct{} // closed and replaced at each change
	gate     chan struct{} // closed while offers are answered
	released sync.Once
	sessions int              // started
	offers   map[string][]int // sessions each article was offered to
	order    []string         // the offers, as they came
	held     map[string]int   // offers without a final reply, by session
	taken    map[string]int   // transfers answered 235 or 239
	doubled  []string         // offered while another session held it
}

func newMarket(streams bool) *market {
	return &market{streams: streams, changed: make(chan struct{}), gate: make(chan struct{}),
		offers: make(map[string][]int), held: make(map[string]int), taken: make(map[string]int)}
}

// update runs change under the lock and wakes every wait.
func (m *market) update(change func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	change()
	close(m.changed)
	m.changed = make(chan struct{})
}

// release lets the sessions answer.
func (m *market) release() {
	m.released.Do(func() { close(m.gate) })
}

// wait waits until done, which runs under the lock, reports true.
func (m *market) wait(t testing.TB, what string, done func() bool) {
	t.Helper()
	timeout := time.After(fakeWait)
	for {
		m.mu.Lock()
		ok, changed := done(), m.changed
		m.mu.Unlock()
		if ok {
			return
		}
		select {
		case <-changed:
		case <-timeout:
			t.Fatalf("the downstream did not see %s", what)
		}
	}
}

// waitSessions waits until n sessions hold offers without a reply.
func (m *market) waitSessions(t *testing.T, n int) {
	t.Helper()
	m.wait(t, fmt.Sprintf("offers on %d sessions", n), func() bool {
		busy := make(map[int]bool)
		for _, session := range m.held {
			busy[session] = true
		}
		return len(busy) == n
	})
}

func (m *market) offered(id string, session int) {
	m.update(func() {
		if _, found := m.held[id]; found {
			m.doubled = append(m.doubled, id)
		}
		m.held[id] = session
		m.offers[id] = append(m.offers[id], session)
		m.order = append(m.order, id)
	})
}

func (m *market) answered(id string) {
	m.update(func() {
		delete(m.held, id)
		m.taken[id]++
	})
}

// play is the script of each session. A session that ends, by the client or
// by breaks, holds nothing any more.
func (m *market) play(w *wire) error {
	var session int
	took := false
	m.update(func() {
		m.sessions++
		session, took = m.sessions, len(m.taken) == m.others
	})
	drop := func() {
		m.update(func() {
			for id, holder := range m.held {
				if holder == session {
					delete(m.held, id)
				}
			}
		})
		_ = w.conn.Close()
		w.reader.Reset(strings.NewReader("")) // What the client sent meanwhile is lost.
	}
	capabilities := ihaveCapabilities
	if m.streams {
		capabilities = streamingCapabilities
	}
	if err := capabilities(w); err != nil {
		return err
	}
	// The client may stay idle as long as the test takes.
	if err := w.conn.SetDeadline(time.Time{}); err != nil {
		return err
	}
	for {
		line, err := w.reader.ReadString('\n')
		if err != nil {
			drop()
			return nil // The client closed the session.
		}
		command, id, _ := strings.Cut(strings.TrimSuffix(line, "\r\n"), " ")
		breaksOnBad := func() {
			drop()
			m.update(func() {
				if !took {
					m.stalls++
				}
			})
		}
		var reply string
		switch command {
		case "CHECK":
			m.offered(id, session)
			reply = "238 " + id
		case "IHAVE":
			m.offered(id, session)
			reply = "335 Send it"
		case "TAKETHIS":
			if _, err := nntpwire.ReadArticle(w.reader, articleLimit); err != nil {
				drop()
				return nil
			}
			if id == m.bad {
				breaksOnBad()
				return nil
			}
			m.answered(id)
			took = true
			reply = "239 " + id
		default:
			return fmt.Errorf("unexpected command %q", line)
		}
		<-m.gate
		if id == m.bad && !m.badBody {
			breaksOnBad()
			return nil
		}
		if m.slow != nil && session == 2 {
			<-m.slow
		}
		if m.breaks != nil && m.breaks(command) {
			drop()
			return nil
		}
		if w.send(reply) != nil {
			drop()
			return nil
		}
		if command != "IHAVE" {
			continue
		}
		if _, err := nntpwire.ReadArticle(w.reader, articleLimit); err != nil {
			drop()
			return nil
		}
		if id == m.bad {
			breaksOnBad()
			return nil
		}
		m.answered(id)
		took = true
		if w.send("235 Thanks") != nil {
			drop()
			return nil
		}
	}
}

// serve gives every further session to the market.
func (m *market) serve(h *harness, sessions int) {
	h.t.Cleanup(m.release) // A session that waits would hold up the harness.
	for range sessions {
		h.peer.play(m.play)
	}
}

// wantOnce checks that every article was offered once, and how many
// sessions shared them.
func (m *market) wantOnce(t *testing.T, ids []string, sessions int) {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	used := make(map[int]bool)
	for _, id := range ids {
		if len(m.offers[id]) != 1 {
			t.Errorf("%s was offered on sessions %v, want one offer", id, m.offers[id])
			continue
		}
		used[m.offers[id][0]] = true
	}
	if len(used) != sessions || m.sessions != sessions {
		t.Errorf("%d sessions opened and %d delivered, want %d", m.sessions, len(used), sessions)
	}
}

// bothModes runs a test against a streaming and an IHAVE downstream.
func bothModes(t *testing.T, test func(*testing.T, bool)) {
	t.Parallel()
	for name, streams := range map[string]bool{"streaming": true, "IHAVE": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			test(t, streams)
		})
	}
}

// TestSeveralConnectionsShareTheQueue checks that a backlog is delivered
// over the agreed number of connections, each article offered once.
func TestSeveralConnectionsShareTheQueue(t *testing.T) {
	bothModes(t, func(t *testing.T, streams bool) {
		h := newHarness(t, harnessOptions{})
		ids := h.addMany(200)
		m := newMarket(streams)
		m.serve(h, 10)
		h.start()
		m.waitSessions(t, 4)
		m.release()
		h.waitQueue()
		m.wantOnce(t, ids, 4)
		h.wantCounts(200, 0, 0)
		if _, inFlight, _ := h.flow.Status(fakePeer); len(inFlight) != 0 {
			t.Errorf("%d articles still in transfer", len(inFlight))
		}
	})
}

// TestLastArticlesAreFoundBehindTakenOnes has one connection take more
// articles than delivery reads at a time. They stay queued until it is done
// with them, and must not hide the rest from the other connection.
func TestLastArticlesAreFoundBehindTakenOnes(t *testing.T) {
	t.Parallel()
	h := newHarness(t, harnessOptions{window: 512, connections: 2})
	ids := h.addMany(1024 + 10) // The first connection takes two windows.
	m := newMarket(true)
	m.serve(h, 10)
	h.start()
	m.waitSessions(t, 2)
	m.mu.Lock()
	if got := m.offers[ids[1024]]; len(got) != 1 || got[0] != 2 {
		t.Errorf("the second connection was not offered the first article left: %v", got)
	}
	m.mu.Unlock()
	m.release()
	h.waitQueue()
	m.wantOnce(t, ids, 2)
}

// TestSlowConnectionKeepsItsArticles has one connection answer nothing while
// the other delivers everything else. What the slow one has taken is not
// offered on the other.
func TestSlowConnectionKeepsItsArticles(t *testing.T) {
	bothModes(t, func(t *testing.T, streams bool) {
		o := harnessOptions{connections: 2}
		if !streams {
			// The first connection takes all until it knows the peer, then
			// gives back most of it, for the other to take.
			o.window = 60
		}
		h := newHarness(t, o)
		ids := h.addMany(60)
		m := newMarket(streams)
		m.slow = make(chan struct{})
		unblock := sync.OnceFunc(func() { close(m.slow) })
		t.Cleanup(unblock)
		m.serve(h, 10)
		h.start()
		m.waitSessions(t, 2)
		m.release()
		taken := len(ids) - 16 // an IHAVE batch
		if streams {
			taken = len(ids) / 2
		}
		m.wait(t, "the other connection's articles", func() bool { return len(m.taken) == taken })
		h.settle()
		unblock()
		h.waitQueue()
		m.wantOnce(t, ids, 2)
	})
}

// TestSmallQueueUsesOneConnection checks that nothing further opens when
// the first connection has taken everything, however slowly it answers.
func TestSmallQueueUsesOneConnection(t *testing.T) {
	bothModes(t, func(t *testing.T, streams bool) {
		h := newHarness(t, harnessOptions{})
		ids := h.addMany(5)
		m := newMarket(streams)
		m.serve(h, 10)
		h.start()
		m.waitSessions(t, 1)
		h.offset.Add(int64(10 * time.Second))
		h.settle()
		m.release()
		h.waitQueue()
		m.wantOnce(t, ids, 1)
	})
}

// TestOneConnectionBreaks checks that a connection lost in a transfer
// leaves the others going, that its article is offered again after the
// retry delay, and that the peer is not held back.
func TestOneConnectionBreaks(t *testing.T) {
	bothModes(t, func(t *testing.T, streams bool) {
		h := newHarness(t, harnessOptions{connections: 2})
		ids := h.addMany(60)
		m := newMarket(streams)
		var once sync.Once
		m.breaks = func(command string) (broken bool) {
			if command != "CHECK" {
				once.Do(func() { broken = true })
			}
			return broken
		}
		m.serve(h, 10)
		h.start()
		m.waitSessions(t, 2)
		h.freeze() // A retry would end a transfer that was left behind.
		m.release()
		rest := len(ids) - 1
		if streams {
			rest = len(ids) / 2 // The broken one had a window of offers out.
		}
		m.wait(t, "the rest", func() bool { return len(m.taken) >= rest })
		h.waitFor("end of every transfer", func() bool {
			_, inFlight, _ := h.flow.Status(fakePeer)
			return len(inFlight) == 0
		})
		h.drainWithRetries()
		m.mu.Lock()
		defer m.mu.Unlock()
		for _, id := range ids {
			if m.taken[id] < 1 {
				t.Errorf("%s was never taken", id)
			}
		}
		if len(m.doubled) != 0 {
			t.Errorf("offered on two sessions at once: %q", m.doubled)
		}
	})
}

// TestBreakingConnectionsLoseAndRepeatNothing has the downstream drop
// sessions at random. No article may be with two sessions at a time, and
// none may stay behind.
func TestBreakingConnectionsLoseAndRepeatNothing(t *testing.T) {
	bothModes(t, func(t *testing.T, streams bool) {
		h := newHarness(t, harnessOptions{})
		ids := h.addMany(300)
		m := newMarket(streams)
		var mu sync.Mutex
		random := rand.New(rand.NewPCG(1, 2))
		m.breaks = func(string) bool {
			mu.Lock()
			defer mu.Unlock()
			return random.IntN(25) == 0
		}
		m.release()
		m.serve(h, 250)
		h.start()
		h.drainWithRetries()
		m.mu.Lock()
		defer m.mu.Unlock()
		for _, id := range ids {
			if m.taken[id] < 1 {
				t.Errorf("%s was never taken", id)
			}
		}
		if len(m.doubled) != 0 {
			t.Errorf("offered on two sessions at once: %q", m.doubled)
		}
	})
}

// TestFurtherConnectionRefused checks that the open connection goes on when
// the downstream refuses another, that gonn tries again only after a
// minute, and what it logs.
func TestFurtherConnectionRefused(t *testing.T) {
	var log logBuffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	const refusal = "level=WARN msg=\"additional outbound connection failed\" peer=" + fakePeer

	h := newHarness(t, harnessOptions{})
	ids := h.addMany(100)
	m := newMarket(false)
	m.serve(h, 1)
	for range 5 {
		h.peer.play(func(w *wire) error {
			if err := w.expect("CAPABILITIES"); err != nil {
				return err
			}
			return w.send("400 Too many connections")
		})
	}
	h.start()
	m.waitSessions(t, 1)
	h.waitFor("logged refusal", func() bool { return strings.Contains(log.String(), refusal) })
	h.waitOpen(1)
	h.offset.Add(int64(30 * time.Second))
	h.settle()
	if got := h.peer.sessions.Load(); got != 2 {
		t.Fatalf("%d sessions within a minute of the refusal, want 2", got)
	}
	h.offset.Add(int64(31 * time.Second))
	h.waitAccepted(3)
	m.release()
	h.waitQueue()
	m.wantOnce(t, ids, 1)
	h.stop()

	if got := strings.Count(log.String(), refusal); got != 1 {
		t.Errorf("logged %d refusals of an additional connection, want 1", got)
	}
	if strings.Contains(log.String(), "msg=\"outbound connection") {
		t.Error("logged a failure or a recovery of the peer")
	}
	if t.Failed() {
		t.Log(log.String())
	}
}

// TestBrokenConnectionIsReplacedAfterRefusal has the downstream take two
// connections and refuse a third. When one of the two breaks, gonn replaces
// it after the retry delay, but tries the third only after its minute.
func TestBrokenConnectionIsReplacedAfterRefusal(t *testing.T) {
	t.Parallel()
	h := newHarness(t, harnessOptions{})
	h.addMany(100)
	m := newMarket(false)
	m.slow = make(chan struct{}) // Holds the second session.
	hold := make(chan struct{})  // Holds the replacement.
	unblock := sync.OnceFunc(func() { close(m.slow); close(hold) })
	t.Cleanup(unblock)
	var asked atomic.Int32
	m.breaks = func(string) bool {
		if asked.Add(1) == 1 {
			return true
		}
		<-hold
		return false
	}
	m.serve(h, 2)
	h.peer.play(func(w *wire) error {
		if err := w.expect("CAPABILITIES"); err != nil {
			return err
		}
		return w.send("400 Too many connections")
	})
	m.serve(h, 10)
	h.start()
	h.waitAccepted(3)
	h.waitOpen(2)
	m.release()
	h.waitOpen(1)

	for range 3 {
		h.offset.Add(int64(5 * time.Second))
		h.settle()
	}
	if got := h.peer.sessions.Load(); got != 4 {
		t.Fatalf("%d sessions within a minute of the refusal, want 4: two, the refused one and a replacement", got)
	}
	h.waitOpen(2)
	h.offset.Add(int64(time.Minute))
	h.waitAccepted(5)
	unblock()
	h.drainWithRetries()
}

// logBuffer is a log a test reads while delivery writes it.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// TestFencesHoldForAllConnections has a transfer open on each of two
// connections and pauses or purges. Both transfers
// finish and count, and nothing more is offered under the old agreement.
func TestFencesHoldForAllConnections(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		fence  func(*harness)
		queued int // after both connections closed
	}{
		{"pause", func(h *harness) {
			h.publish(func(p *peers.Peer) { p.OutboundPaused = true })
		}, 98},
		{"purge", func(h *harness) {
			if removed, err := h.service.Purge(fakePeer); err != nil || removed != 98 {
				h.t.Errorf("purged %d, %v; want 98", removed, err)
			}
		}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, harnessOptions{connections: 2})
			h.addMany(100)
			m := newMarket(false)
			m.serve(h, 10)
			h.start()
			m.waitSessions(t, 2)
			h.waitTransfers(2)
			c.fence(h)
			m.release()
			h.peer.waitEnded(t, 2)
			if got := len(h.queuedIDs()); got != c.queued {
				t.Errorf("%d articles queued, want %d", got, c.queued)
			}
			h.wantCounts(2, 0, 0)

			// After a resume, or with new work after the purge, delivery
			// goes on.
			h.publish(func(p *peers.Peer) { p.OutboundPaused = false })
			h.add("<later@many.test>")
			h.drainWithRetries()
			h.wantCounts(int64(2+c.queued+1), 0, 0)
		})
	}
}

// TestChangedAgreementEndsAllConnections checks that both connections end
// after their batch and delivery goes on under the new agreement.
func TestChangedAgreementEndsAllConnections(t *testing.T) {
	t.Parallel()
	h := newHarness(t, harnessOptions{connections: 2})
	ids := h.addMany(100)
	m := newMarket(false)
	m.serve(h, 10)
	h.start()
	m.waitSessions(t, 2)
	h.publish(func(p *peers.Peer) { p.Outbound.Connections = 1 })
	m.release()
	h.peer.waitEnded(t, 2)
	h.drainWithRetries()
	m.wantOnce(t, ids, 3) // The third took what the old ones left.
}

// TestRemoveEndsAllConnectionsAtOnce checks that removing the peer waits
// for no transfer and reports the worker gone only once both connections
// are.
func TestRemoveEndsAllConnectionsAtOnce(t *testing.T) {
	t.Parallel()
	h := newHarness(t, harnessOptions{connections: 2})
	h.addMany(100)
	m := newMarket(false)
	m.serve(h, 10)
	h.start()
	m.waitSessions(t, 2)
	h.publish(nil)
	select {
	case <-h.flow.Remove(fakePeer):
	case <-time.After(fakeWait):
		t.Fatal("the delivery worker did not end")
	}
	if err := h.service.DiscardQueue(fakePeer); err != nil {
		t.Fatal(err)
	}
}

// TestIdleConnectionsClose checks that each connection closes after 30
// seconds without work, and that a trickle of articles keeps only one open.
func TestIdleConnectionsClose(t *testing.T) {
	bothModes(t, func(t *testing.T, streams bool) {
		h := newHarness(t, harnessOptions{connections: 3})
		h.addMany(120)
		m := newMarket(streams)
		m.serve(h, 10)
		h.start()
		m.waitSessions(t, 3)
		m.release()
		h.waitQueue()
		h.settle() // The connections are idle from now on.

		h.offset.Add(int64(20 * time.Second))
		h.add("<trickle@many.test>")
		h.waitQueue()
		h.settle()
		if got := h.peer.ended.Load(); got != 0 {
			t.Fatalf("%d connections closed after 20 seconds", got)
		}
		h.offset.Add(int64(15 * time.Second))
		h.peer.waitEnded(t, 2)
		h.settle()
		if got := h.peer.ended.Load(); got != 2 {
			t.Fatalf("%d connections closed, want the two without work", got)
		}
		h.offset.Add(int64(16 * time.Second))
		h.peer.waitEnded(t, 3)
		if got := h.peer.sessions.Load(); got != 3 {
			t.Fatalf("%d sessions, want 3", got)
		}
	})
}

// TestOpenConnectionsAreCounted checks the number of open connections with
// none, one and several, and that it is 0 however the last ones end.
func TestOpenConnectionsAreCounted(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		breaks bool // The downstream drops each session once released.
		end    func(*harness, *market)
	}{
		{"idle", false, func(h *harness, m *market) {
			m.release()
			h.waitQueue()
			h.waitOpen(3)
			// A connection may report its last batch only after the clock
			// moved, and is idle from then on.
			h.waitFor("closed connections", func() bool {
				h.offset.Add(int64(31 * time.Second))
				return h.service.OpenConnections(fakePeer) == 0
			})
		}},
		{"broken", true, func(h *harness, m *market) { m.release() }},
		{"pause", false, func(h *harness, m *market) {
			h.publish(func(p *peers.Peer) { p.OutboundPaused = true })
			m.release()
		}},
		{"remove", false, func(h *harness, m *market) {
			h.publish(nil)
			<-h.flow.Remove(fakePeer)
			if got := h.service.OpenConnections(fakePeer); got != 0 {
				h.t.Errorf("%d connections open after the removal, want 0", got)
			}
		}},
		{"stop", false, func(h *harness, m *market) {
			h.stop()
			if got := h.service.OpenConnections(fakePeer); got != 0 {
				h.t.Errorf("%d connections open after delivery stopped, want 0", got)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			bothModes(t, func(t *testing.T, streams bool) {
				h := newHarness(t, harnessOptions{connections: 3})
				h.addMany(5)
				m := newMarket(streams)
				m.breaks = func(string) bool { return c.breaks }
				m.serve(h, 3)
				h.waitOpen(0)
				h.start()
				m.waitSessions(t, 1)
				h.waitOpen(1)
				for i := range 60 {
					h.add(fmt.Sprintf("<more-%d@many.test>", i))
				}
				m.waitSessions(t, 3)
				h.waitOpen(3)
				c.end(h, m)
				h.waitOpen(0)
			})
		})
	}
}

// waitOpen waits until n connections are open, as peer status and the
// counters show them.
func (h *harness) waitOpen(n int) {
	h.t.Helper()
	h.waitFor(fmt.Sprintf("%d open connections", n), func() bool {
		return h.service.OpenConnections(fakePeer) == n && h.counts().Connections == n
	})
}

// waitAccepted waits until the downstream has seen n sessions.
func (h *harness) waitAccepted(n int32) {
	h.t.Helper()
	h.waitFor(fmt.Sprintf("%d sessions", n), func() bool { return h.peer.sessions.Load() >= n })
}

// waitTransfers waits until n articles are in transfer.
func (h *harness) waitTransfers(n int) {
	h.t.Helper()
	h.waitFor(fmt.Sprintf("%d transfers", n), func() bool {
		_, inFlight, _ := h.flow.Status(fakePeer)
		return len(inFlight) == n
	})
}

// drainWithRetries moves the clock past the retry delay again and again
// until the queue is empty.
func (h *harness) drainWithRetries() {
	h.t.Helper()
	h.waitFor("an empty queue", func() bool {
		if len(h.queuedIDs()) == 0 {
			return true
		}
		h.retry()
		return false
	})
}

func (h *harness) waitFor(what string, done func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(fakeWait)
	for !done() {
		if time.Now().After(deadline) {
			h.t.Fatalf("no %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
