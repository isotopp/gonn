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

	"gonn/internal/counters"
	"gonn/internal/peerflow"
	"gonn/internal/peers"
	"gonn/internal/queue"
	"gonn/internal/spool"

	"gonn/internal/site"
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
	agreement peers.Outbound
	deadline  time.Time
}

func (b *outboundBackoff) holds(agreement peers.Outbound, at time.Time) bool {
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
func (b *furtherBackoff) holds(agreement peers.Outbound, connections int, at time.Time) bool {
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
			if peer.Outbound == nil || peer.OutboundPaused || active[peer.Name] {
				continue
			}
			if backoff := backoffs[peer.Name]; backoff.holds(*peer.Outbound, at) {
				continue
			}
			link := s.attach(ctx, peer.Name)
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
					result.backoff = outboundBackoff{agreement: *peer.Outbound, deadline: now().Add(outboundRetryDelay)}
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
		current.Outbound != nil && !current.OutboundPaused && *current.Outbound == *peer.Outbound
}

// An attempt delivers one batch, and gives every entry of it back to the
// queue. Retry times are relative to the end of each bounded batch, so deferred
// work does not immediately refill the next batch. Settled entries leave the
// queue together, once per streaming window or batch.
type outboundAttempt struct {
	server    *Service
	link      *peerflow.OutboundLink
	peer      string
	store     *queue.Store
	unwritten *unwritten
	now       func() time.Time
	window    time.Duration
	counters  *counters.Delivery
	// An entry of the batch is in one of these until the queue has it back:
	// untouched, then retry once it was offered, and settled when it is done.
	untouched map[int64]queue.Entry
	retry     map[string]queue.Entry
	settled   []queue.Entry
	// transfers are the sequences this attempt has in transfer on the link.
	transfers map[int64]struct{}
}

func (s *Service) newAttempt(link *peerflow.OutboundLink, peer peers.Peer, batch deliveryBatch, now func() time.Time) *outboundAttempt {
	a := &outboundAttempt{
		server: s, link: link, peer: peer.Name, store: batch.store, unwritten: batch.unwritten,
		now: now, window: peer.Outbound.QueueRetention(),
		counters:  s.stats.ForPeer(peer.Name),
		untouched: make(map[int64]queue.Entry, len(batch.entries)),
		retry:     make(map[string]queue.Entry),
		transfers: make(map[int64]struct{}),
	}
	for _, entry := range batch.entries {
		a.untouched[entry.Sequence] = entry
	}
	return a
}

// beginTransfer moves the entry into transfer, and reports whether the link
// still allows it.
func (a *outboundAttempt) beginTransfer(entry queue.Entry) bool {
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
// since the link lives on with the peer's other connections; settled entries
// leave the queue, unsettled ones wait for their retry time, and the rest is
// released.
func (a *outboundAttempt) finish(ctx context.Context) error {
	for sequence := range a.transfers {
		a.finishTransfer(sequence)
	}
	a.release(slices.Collect(maps.Values(a.untouched)))
	return errors.Join(a.flushSettled(ctx), a.deferUnsettled(ctx))
}

// negotiateOutbound dials the downstream, logs in and settles whether the
// session streams.
func negotiateOutbound(ctx context.Context, site string, agreement peers.Outbound) (*outboundClient, bool, error) {
	client, err := dialOutbound(ctx, site, agreement)
	if err != nil {
		return nil, false, err
	}
	streaming, err := client.streaming()
	if err == nil && streaming {
		err = client.startStreamReader()
	}
	if err != nil {
		client.close()
		return nil, false, err
	}
	return client, streaming, nil
}

func (a *outboundAttempt) deliverIHAVEBatch(ctx context.Context, connection *outboundConnection, entries []queue.Entry) error {
	for _, entry := range entries {
		if connection.client == nil {
			// A previous offer aborted its session mid-transfer.
			return nil
		}
		wire, err := a.prepareArticle(ctx, entry)
		if err != nil {
			return err
		}
		if wire == nil {
			continue
		}
		if !a.beginTransfer(entry) {
			return nil
		}
		a.offered(entry)
		sent := time.Now()
		result, err := connection.client.offerIHAVE(entry.MessageID, func() ([]byte, error) {
			// The body is already in memory: recheck only what can change.
			if offer, err := a.stillOffered(ctx, entry); err != nil || !offer {
				return nil, err
			}
			return wire, nil
		})
		if result == counters.DeliveryAborted {
			connection.close()
		}
		if err == nil {
			a.counters.Record(result)
			if result != counters.DeliveryAborted {
				a.counters.RoundTrip(counters.CommandIHAVE, time.Since(sent))
			}
		}
		if err == nil && result != counters.DeliveryDeferred {
			a.settle(entry)
		}
		a.finishTransfer(entry.Sequence)
		if err != nil {
			return err
		}
	}
	return nil
}

// release gives back entries of the batch that were not offered.
func (a *outboundAttempt) release(entries []queue.Entry) {
	for _, entry := range entries {
		delete(a.untouched, entry.Sequence)
	}
	a.store.Release(entries)
}

// offered marks an entry as unsettled until the peer's answer settles it.
func (a *outboundAttempt) offered(entry queue.Entry) {
	delete(a.untouched, entry.Sequence)
	a.retry[entry.MessageID] = entry
}

func (a *outboundAttempt) deferUnsettled(ctx context.Context) error {
	entries := slices.Collect(maps.Values(a.retry))
	until := a.now().Add(outboundRetryDelay)
	err := a.unwritten.postpone(entries, until, a.store.Defer(ctx, entries, until))
	if err != nil {
		a.store.Release(entries)
	}
	return err
}

// settle marks an entry as finished. It is removed from the queue at the
// next flush. If that fails, the entry stays queued and is offered again,
// except if the disk is full: see unwritten.
func (a *outboundAttempt) settle(entry queue.Entry) {
	delete(a.untouched, entry.Sequence)
	delete(a.retry, entry.MessageID)
	a.settled = append(a.settled, entry)
}

func (a *outboundAttempt) flushSettled(ctx context.Context) error {
	err := a.unwritten.settle(a.peer, a.settled, a.store.Settle(ctx, a.settled))
	if err != nil {
		a.store.Release(a.settled)
	}
	a.settled = a.settled[:0]
	return err
}

func (a *outboundAttempt) withinWindow(entry queue.Entry) bool {
	return entry.QueuedAt.After(a.now().Add(-a.window))
}

func (a *outboundAttempt) eligibleArticle(ctx context.Context, entry queue.Entry) ([]byte, error) {
	if !a.withinWindow(entry) {
		a.settle(entry)
		return nil, nil
	}
	raw, err := a.server.readStoredArticle(ctx, entry.MessageID)
	if err != nil {
		a.offered(entry)
		return nil, err
	}
	if raw == nil {
		a.settle(entry)
		return nil, nil
	}
	return raw, nil
}

func (a *outboundAttempt) prepareArticle(ctx context.Context, entry queue.Entry) ([]byte, error) {
	raw, err := a.eligibleArticle(ctx, entry)
	if err != nil || raw == nil {
		return nil, err
	}
	return a.wireArticle(entry, raw), nil
}

// wireArticle returns the bytes to send, or nil after settling an article
// that cannot be forwarded.
func (a *outboundAttempt) wireArticle(entry queue.Entry, raw []byte) []byte {
	wire, err := outboundArticleBytes(raw)
	if err != nil {
		slog.Warn("cannot forward retained article", "message-id", entry.MessageID, "error", err)
		a.settle(entry)
		return nil
	}
	return wire
}

// stillOffered rechecks an article read for CHECK before its body is sent.
// The bytes are already in memory, so only the queue window and a
// withdrawal since the read can change the decision.
func (a *outboundAttempt) stillOffered(ctx context.Context, entry queue.Entry) (bool, error) {
	if !a.withinWindow(entry) {
		a.settle(entry)
		return false, nil
	}
	_, err := a.server.history.Token(ctx, entry.MessageID)
	if errors.Is(err, spool.ErrUnavailable) {
		a.settle(entry)
		return false, nil
	}
	if err != nil {
		a.offered(entry)
		return false, err
	}
	return true, nil
}

// deliverStreamingBatch keeps up to GONN_OUTBOUND_WINDOW CHECKs outstanding.
// A TAKETHIS goes out as soon as the downstream wants the article, while
// later CHECKs and their replies are still in flight. Transfers are not
// limited separately: each comes from a CHECK, and the batch bounds them.
// Counting them against the window would stop new CHECKs whenever a
// window's transfers are in flight, which is lock-step again.
func (a *outboundAttempt) deliverStreamingBatch(ctx context.Context, client *outboundClient, entries []queue.Entry) error {
	type offer struct {
		entry queue.Entry
		body  []byte
		sent  time.Time
	}
	type transfer struct {
		entry queue.Entry
		sent  time.Time
	}
	checks := make(map[string]offer)
	transfers := make(map[string]transfer)
	next, offering := 0, true
	window := a.server.streamWindow
	timer := time.NewTimer(outboundOfferTimeout)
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
			case 438:
				a.counters.Record(counters.DeliveryRefused)
				a.settle(o.entry)
			case 238:
				// Recheck retention after the downstream's reply before
				// sending a body.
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
			return fmt.Errorf("unexpected downstream streaming response (status %d)", reply.code)
		}
		return nil
	}

	for {
		if err := client.conn.SetWriteDeadline(time.Now().Add(outboundOfferTimeout)); err != nil {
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
			raw, err := a.eligibleArticle(ctx, entry)
			if err != nil {
				return err
			}
			if raw == nil {
				continue
			}
			if !a.server.flow.BeginOutbound(a.link, 0) {
				offering = false
				break
			}
			a.offered(entry)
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
		if len(a.settled) >= site.DefaultOutboundWindow {
			if err := a.flushSettled(ctx); err != nil {
				return err
			}
		}
		timer.Reset(outboundOfferTimeout)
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
