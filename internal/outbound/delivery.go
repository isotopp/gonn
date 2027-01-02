package outbound

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/peerflow"
	"github.com/isotopp/gonn/internal/peerqueue"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/spool"
)

const (
	outboundPollInterval  = 500 * time.Millisecond
	outboundDeliveryBatch = 1024
	outboundRetryDelay    = 2 * time.Second
	// An open connection waits this long for new work before closing.
	outboundIdleTime = 30 * time.Second
	// An IHAVE session handles one article at a time, so while the peer may
	// have several connections each takes few: the articles it has not
	// reached yet wait for it alone.
	outboundIHAVEBatch = 16
	// Articles wait this long for an open connection to come free before a
	// further one opens, so a burst does not cost a small feed a login.
	outboundFurtherDelay = 200 * time.Millisecond
	// After a further connection could not be opened, no more than were open
	// then are tried for this long.
	outboundRefusedDelay = time.Minute
)

// Start runs delivery until ctx ends or the returned stop function is
// called; stop waits for every worker to finish.
func (s *Service) Start(ctx context.Context) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(outboundPollInterval)
		defer ticker.Stop()
		s.Run(ctx, time.Now, ticker.C)
	}()
	return func() {
		cancel()
		<-done
	}
}

// outboundBackoff holds something back until a deadline, unless the
// agreement changes first.
type outboundBackoff struct {
	agreement agreement
	deadline  time.Time
}

func (b *outboundBackoff) holds(agreement agreement, at time.Time) bool {
	return b.agreement == agreement && at.Before(b.deadline)
}

// furtherBackoff holds back a peer's further connections after a failure.
type furtherBackoff struct {
	// broken holds them all, after a connection that worked ended.
	broken outboundBackoff
	// refused holds those beyond open, the number that were open when the
	// peer was asked for another and did not take it.
	refused outboundBackoff
	open    int
}

// holds reports whether to open none beside the connections there are.
func (b *furtherBackoff) holds(agreement agreement, connections int, at time.Time) bool {
	return b.broken.holds(agreement, at) || connections >= b.open && b.refused.holds(agreement, at)
}

// wakeups signal that a peer's queue has new work, so an idle
// delivery worker or the dispatcher does not wait for its next poll.
type wakeups struct {
	mu    sync.Mutex
	peers map[string]chan struct{}
	any   chan struct{}
}

func (w *wakeups) forPeer(name string) chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.peers == nil {
		w.peers = make(map[string]chan struct{})
	}
	wake := w.peers[name]
	if wake == nil {
		wake = make(chan struct{}, 1)
		w.peers[name] = wake
	}
	return wake
}

func (w *wakeups) dispatcher() chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.any == nil {
		w.any = make(chan struct{}, 1)
	}
	return w.any
}

func (w *wakeups) notify(name string) {
	signal(w.forPeer(name))
	signal(w.dispatcher())
}

func signal(wake chan struct{}) {
	select {
	case wake <- struct{}{}:
	default:
	}
}

// Run dispatches a delivery worker to every peer with an outbound agreement
// that may deliver, on each tick and each wakeup, until ctx ends or ticks
// closes. A tick also makes the running workers look at their queues and
// idle connections. A peer whose attempt failed waits outboundRetryDelay, by
// now, unless its agreement changes. Start runs it with the clock and a poll
// ticker; tests run it with their own.
func (s *Service) Run(ctx context.Context, now func() time.Time, ticks <-chan time.Time) {
	ctx, cancel := context.WithCancel(ctx)
	var workers sync.WaitGroup
	defer func() {
		cancel()
		workers.Wait()
	}()
	active := make(map[string]bool)
	backoffs := make(map[string]outboundBackoff)
	// Each peer's wait before a further connection. It outlives the worker
	// that set it, and only the peer's current worker uses it.
	further := make(map[string]*furtherBackoff)
	type completion struct {
		name    string
		backoff outboundBackoff
	}
	finished := make(chan completion)

	dispatch := func() {
		settings := s.current()
		registry, enabled := settings.Registry, settings.TransitEnabled
		if !enabled {
			return
		}
		at := now()
		for _, peer := range registry.Entries() {
			agreement := agreementOf(peer)
			if agreement == nil || peer.OutboundPaused || active[peer.Name] {
				continue
			}
			if backoff := backoffs[peer.Name]; backoff.holds(agreement, at) {
				continue
			}
			link := s.attach(ctx, peer.Name, kindOf(agreement))
			if link == nil {
				continue
			}
			active[peer.Name] = true
			wait := further[peer.Name]
			if wait == nil {
				wait = new(furtherBackoff)
				further[peer.Name] = wait
			}
			workers.Go(func() {
				result := completion{name: peer.Name}
				if err := s.deliverPeer(link, peer, now, wait); err != nil && link.Context().Err() == nil {
					slog.Debug("outbound delivery attempt deferred", "peer", peer.Name, "error", err)
					result.backoff = outboundBackoff{agreement: agreement, deadline: now().Add(outboundRetryDelay)}
				}
				s.flow.DetachOutbound(peer.Name, link)
				select {
				case finished <- result:
				case <-ctx.Done():
				}
			})
		}
	}
	wake := s.wake.dispatcher()
	dispatch()
	for {
		select {
		case <-ctx.Done():
			return
		case result := <-finished:
			delete(active, result.name)
			if result.backoff.deadline.IsZero() {
				delete(backoffs, result.name)
			} else {
				backoffs[result.name] = result.backoff
			}
		case _, open := <-ticks:
			if !open {
				return
			}
			for name := range active {
				signal(s.wake.forPeer(name))
			}
			dispatch()
		case <-wake:
			dispatch()
		}
	}
}

// isCurrent reports whether the settings a worker started with still hold.
func (s *Service) isCurrent(peer peers.Peer) bool {
	settings := s.current()
	current, found := settings.Registry.Lookup(peer.Name)
	return found && settings.TransitEnabled &&
		!current.OutboundPaused && agreementOf(current) == agreementOf(peer)
}

// An attempt delivers one batch, and gives every entry of it back to the queue,
// each once. Retry times are relative to the end of each bounded batch, so
// deferred work does not immediately refill the next batch.
type outboundAttempt struct {
	server   *Service
	link     *peerflow.OutboundLink
	queue    *peerqueue.Queue
	now      func() time.Time
	window   time.Duration
	counters *counters.Delivery
	// An entry of the batch that is not settled yet is in one of these, by
	// sequence: in retry if it is to wait for another try, because it was offered
	// or could not be read, and otherwise in untouched.
	untouched map[int64]peerqueue.Entry
	retry     map[int64]peerqueue.Entry
	// transfers are the sequences this attempt has in transfer on the link.
	transfers map[int64]struct{}
}

func (s *Service) newAttempt(link *peerflow.OutboundLink, peer peers.Peer, batch deliveryBatch, now func() time.Time) *outboundAttempt {
	a := &outboundAttempt{
		server: s, link: link, queue: batch.queue,
		now: now, window: peer.QueueRetention(),
		counters:  s.stats.ForPeer(peer.Name),
		untouched: make(map[int64]peerqueue.Entry, len(batch.entries)),
		retry:     make(map[int64]peerqueue.Entry),
		transfers: make(map[int64]struct{}),
	}
	for _, entry := range batch.entries {
		a.untouched[entry.Sequence] = entry
	}
	return a
}

// beginTransfer moves the entry into transfer, and reports whether the link
// still allows it.
func (a *outboundAttempt) beginTransfer(entry peerqueue.Entry) bool {
	if !a.server.flow.BeginOutbound(a.link, entry.Sequence) {
		return false
	}
	a.transfers[entry.Sequence] = struct{}{}
	return true
}

func (a *outboundAttempt) finishTransfer(sequence int64) {
	a.server.flow.FinishOutbound(a.link, sequence)
	delete(a.transfers, sequence)
}

// finish ends the attempt: transfers cut off by a broken connection are over,
// since the link lives on with the peer's other connections; what is in retry
// waits for its time, and the rest is released.
func (a *outboundAttempt) finish() {
	for sequence := range a.transfers {
		a.finishTransfer(sequence)
	}
	a.queue.Release(slices.Collect(maps.Values(a.untouched)))
	a.queue.Defer(slices.Collect(maps.Values(a.retry)), a.now().Add(outboundRetryDelay))
}

// negotiateOutbound opens a session with the downstream and settles whether
// it streams.
func negotiateOutbound(ctx context.Context, site string, agreement agreement) (*outboundClient, bool, error) {
	client, err := openSession(ctx, site, agreement)
	if err != nil {
		return nil, false, err
	}
	streaming, err := client.streaming()
	if err == nil && streaming {
		err = client.startStreamReader()
	}
	if err != nil {
		client.close()
		return nil, false, &stepError{counters.StepNegotiate, err}
	}
	return client, streaming, nil
}

func (a *outboundAttempt) deliverIHAVEBatch(ctx context.Context, connection *outboundConnection, entries []peerqueue.Entry) error {
	for _, entry := range entries {
		if connection.client == nil {
			// A previous offer aborted its session mid-transfer.
			return nil
		}
		raw := a.eligibleArticle(entry)
		if raw == nil {
			continue
		}
		if offer, err := a.stillOffered(ctx, entry); err != nil {
			return err
		} else if !offer {
			continue
		}
		wire := a.wireArticle(entry, raw)
		if wire == nil {
			continue
		}
		if !a.beginTransfer(entry) {
			return nil
		}
		a.retryLater(entry, true)
		sent := time.Now()
		result, err := connection.client.offerIHAVE(entry.MessageID, func() ([]byte, error) {
			// It can have been withdrawn while the peer thought about the offer.
			if offer, err := a.stillOffered(ctx, entry); err != nil || !offer {
				return nil, err
			}
			return wire, nil
		})
		if result == counters.DeliveryAborted {
			a.counters.Record(result)
			connection.close()
		} else if err == nil {
			a.counters.Record(result)
			a.counters.RoundTrip(counters.CommandIHAVE, time.Since(sent))
			if result == counters.DeliveryDeferred {
				a.retryLater(entry, false)
			} else {
				a.settle(entry)
			}
		}
		a.finishTransfer(entry.Sequence)
		if err != nil {
			return err
		}
	}
	return nil
}

// release gives back entries of the batch that were not offered.
func (a *outboundAttempt) release(entries []peerqueue.Entry) {
	for _, entry := range entries {
		delete(a.untouched, entry.Sequence)
	}
	a.queue.Release(entries)
}

// retryLater has the entry wait for another try, unless it is settled before the
// attempt ends. One that was offered and has no answer is next offered alone: it
// may be what broke the session, and would take others with it again.
func (a *outboundAttempt) retryLater(entry peerqueue.Entry, unanswered bool) {
	delete(a.untouched, entry.Sequence)
	entry.Alone = unanswered
	a.retry[entry.Sequence] = entry
}

// clearSuspicion has what waits for another try offered with others again: the
// downstream refused the feed, so no article of it broke the session.
func (a *outboundAttempt) clearSuspicion() {
	for sequence, entry := range a.retry {
		entry.Alone = false
		a.retry[sequence] = entry
	}
}

// settle takes an entry out of the queue for good.
func (a *outboundAttempt) settle(entry peerqueue.Entry) {
	delete(a.untouched, entry.Sequence)
	delete(a.retry, entry.Sequence)
	a.queue.Settle([]peerqueue.Entry{entry})
}

// drop settles an entry that the peer does not get.
func (a *outboundAttempt) drop(entry peerqueue.Entry, reason counters.DropReason) {
	a.counters.Dropped(reason, 1)
	a.settle(entry)
}

func (a *outboundAttempt) withinWindow(entry peerqueue.Entry) bool {
	return entry.QueuedAt.After(a.now().Add(-a.window))
}

// eligibleArticle returns the stored article. It returns nil for an entry that is
// too old or whose body is overwritten, which it settles, and for one whose body
// cannot be read, which has to wait.
func (a *outboundAttempt) eligibleArticle(entry peerqueue.Entry) []byte {
	if !a.withinWindow(entry) {
		a.drop(entry, counters.DroppedExpired)
		return nil
	}
	raw, err := a.server.storage.ReadArticle(entry.Token)
	if err != nil {
		slog.Debug("read article for a peer", "message-id", entry.MessageID, "error", err)
		a.retryLater(entry, false)
		return nil
	}
	if raw == nil {
		a.drop(entry, counters.DroppedOverwritten)
	}
	return raw
}

// wireArticle returns the bytes to send, or nil after settling an article
// that cannot be forwarded.
func (a *outboundAttempt) wireArticle(entry peerqueue.Entry, raw []byte) []byte {
	wire, err := outboundArticleBytes(raw)
	if err != nil {
		slog.Warn("cannot forward retained article", "message-id", entry.MessageID, "error", err)
		a.drop(entry, counters.DroppedMalformed)
		return nil
	}
	return wire
}

// stillOffered asks the article store whether the article may be sent: the body
// of a withdrawn one stays in its buffer. If not, or if the entry has become too
// old, it settles the entry. One that the store cannot look up has to wait. The
// only error is that ctx has ended.
func (a *outboundAttempt) stillOffered(ctx context.Context, entry peerqueue.Entry) (bool, error) {
	if !a.withinWindow(entry) {
		a.drop(entry, counters.DroppedExpired)
		return false, nil
	}
	_, err := a.server.history.Token(ctx, entry.MessageID)
	if errors.Is(err, spool.ErrUnavailable) {
		a.drop(entry, counters.DroppedWithdrawn)
		return false, nil
	}
	if err != nil {
		a.retryLater(entry, false)
		return false, ctx.Err()
	}
	return true, nil
}

// deliverStreamingBatch keeps up to GONN_OUTBOUND_WINDOW CHECKs outstanding.
// A TAKETHIS goes out as soon as the downstream wants the article, while
// later CHECKs and their replies are still in flight. Transfers are not
// limited separately: each comes from a CHECK, and the batch bounds them.
// Counting them against the window would stop new CHECKs whenever a
// window's transfers are in flight, which is lock-step again.
func (a *outboundAttempt) deliverStreamingBatch(ctx context.Context, client *outboundClient, entries []peerqueue.Entry) error {
	type offer struct {
		entry peerqueue.Entry
		body  []byte
		sent  time.Time
	}
	type transfer struct {
		entry peerqueue.Entry
		sent  time.Time
	}
	checks := make(map[string]offer)
	transfers := make(map[string]transfer)
	next, offering := 0, true
	window := a.server.streamWindow
	timer := time.NewTimer(client.offerTimeout)
	defer timer.Stop()

	handle := func(reply streamReply) error {
		switch reply.code {
		case 238, 431, 438:
			o, found := checks[reply.id]
			if !found {
				return fmt.Errorf("uncorrelated downstream CHECK response (status %d)", reply.code)
			}
			delete(checks, reply.id)
			a.counters.RoundTrip(counters.CommandCHECK, reply.at.Sub(o.sent))
			switch reply.code {
			case 431:
				a.counters.Record(counters.DeliveryDeferred)
				a.retryLater(o.entry, false)
			case 438:
				a.counters.Record(counters.DeliveryRefused)
				a.settle(o.entry)
			case 238:
				offer, err := a.stillOffered(ctx, o.entry)
				if err != nil || !offer {
					return err
				}
				wire := a.wireArticle(o.entry, o.body)
				if wire == nil {
					return nil
				}
				if !a.beginTransfer(o.entry) {
					offering = false
					return nil
				}
				if err := client.writeTakeThis(reply.id, wire); err != nil {
					return err
				}
				transfers[reply.id] = transfer{entry: o.entry, sent: time.Now()}
			}
		case 239, 439:
			t, found := transfers[reply.id]
			if !found {
				return fmt.Errorf("uncorrelated downstream TAKETHIS response (status %d)", reply.code)
			}
			delete(transfers, reply.id)
			entry := t.entry
			a.counters.RoundTrip(counters.CommandTAKETHIS, reply.at.Sub(t.sent))
			if reply.code == 239 {
				a.counters.Record(counters.DeliveryAccepted)
			} else {
				a.counters.Record(counters.DeliveryRefused)
			}
			a.settle(entry)
			a.finishTransfer(entry.Sequence)
		default:
			return &statusError{"unexpected downstream streaming response", reply.code}
		}
		return nil
	}

	for {
		if err := client.conn.SetWriteDeadline(time.Now().Add(client.offerTimeout)); err != nil {
			return err
		}
		for offering && next < len(entries) && len(checks) < window {
			entry := entries[next]
			next++
			if _, found := checks[entry.MessageID]; found {
				continue // A repeated ID waits for the next batch.
			}
			if _, found := transfers[entry.MessageID]; found {
				continue
			}
			raw := a.eligibleArticle(entry)
			if raw == nil {
				continue
			}
			if !a.server.flow.BeginOutbound(a.link, 0) {
				offering = false
				break
			}
			a.retryLater(entry, true)
			checks[entry.MessageID] = offer{entry: entry, body: raw, sent: time.Now()}
			if _, err := client.writer.WriteString("CHECK " + entry.MessageID + "\r\n"); err != nil {
				return err
			}
		}
		if len(checks)+len(transfers) == 0 {
			return nil
		}
		if err := client.writer.Flush(); err != nil {
			return err
		}
		timer.Reset(client.offerTimeout)
		reply, err := client.nextReply(ctx, timer.C)
		if err != nil {
			return err
		}
		// Answer every reply that has already arrived before flushing, so
		// several transfers share a write.
		for {
			if err := handle(reply); err != nil {
				return err
			}
			var ready bool
			if reply, ready = client.pendingReply(); !ready {
				break
			}
			if reply.err != nil {
				return reply.err
			}
		}
	}
}
