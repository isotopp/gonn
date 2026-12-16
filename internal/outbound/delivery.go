package outbound

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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

type outboundBackoff struct {
	agreement peers.Outbound
	deadline  time.Time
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
	for _, wake := range []chan struct{}{w.forPeer(name), w.dispatcher()} {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

// Run dispatches a delivery worker to every peer with an outbound agreement
// that may deliver, on each tick and each wakeup, until ctx ends or ticks
// closes. A peer whose attempt failed waits outboundRetryDelay, by now,
// unless its agreement changes. Start runs it with the clock and a poll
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
			if backoff := backoffs[peer.Name]; backoff.agreement == *peer.Outbound && at.Before(backoff.deadline) {
				continue
			}
			link := s.attach(ctx, peer.Name)
			if link == nil {
				continue
			}
			active[peer.Name] = true
			workers.Go(func() {
				result := completion{name: peer.Name}
				if err := s.deliverPeer(link, peer, now); err != nil && link.Context().Err() == nil {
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
			dispatch()
		case <-wake:
			dispatch()
		}
	}
}

// outboundConnection is one authenticated downstream session, kept open
// across batches while the peer has work.
type outboundConnection struct {
	client    *outboundClient
	streaming bool
}

func (c *outboundConnection) close() {
	if c.client != nil {
		c.client.close()
		c.client = nil
	}
}

// deliverPeer sends batches over one connection until the queue has had no
// eligible work for outboundIdleTime, the link retires, or the peer's
// agreement changes. A change ends the worker so the dispatcher starts a
// new one with the new settings.
func (s *Service) deliverPeer(link *peerflow.OutboundLink, peer peers.Peer, now func() time.Time) error {
	var connection outboundConnection
	defer connection.close()
	wake := s.wake.forPeer(peer.Name)
	idleSince := time.Now()
	for {
		// A retiring link (pause or purge) ends the worker, and the
		// dispatcher attaches a fresh one once the peer may deliver again.
		if link.Context().Err() != nil || !s.flow.BeginOutbound(link, 0) || !s.isCurrent(peer) {
			return nil
		}
		worked, err := s.deliverPeerBatch(link, peer, now, &connection)
		if err != nil {
			return err
		}
		if worked {
			idleSince = time.Now()
			continue
		}
		if connection.client == nil || time.Since(idleSince) >= outboundIdleTime {
			return nil
		}
		select {
		case <-link.Context().Done():
			return nil
		case <-wake:
		case <-time.After(outboundPollInterval):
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

// An attempt tracks work offered to the peer and unsettled after a reply or
// transport error. Retry times are relative to the end of each bounded batch,
// so deferred work does not immediately refill the next batch. Settled
// entries are acknowledged together, once per streaming window or batch.
type outboundAttempt struct {
	server   *Service
	link     *peerflow.OutboundLink
	store    *queue.Store
	now      func() time.Time
	window   time.Duration
	counters *counters.Delivery
	retry    map[string]queue.Entry
	settled  []queue.Entry
}

// deliverPeerBatch offers one batch of eligible entries and reports whether
// there were any. It dials or reuses the connection only when an entry
// still has a body to send.
func (s *Service) deliverPeerBatch(link *peerflow.OutboundLink, peer peers.Peer, now func() time.Time, connection *outboundConnection) (worked bool, deliveryErr error) {
	ctx := link.Context()
	store, err := s.queues.existingForPeer(ctx, peer.Name)
	if err != nil || store == nil {
		return false, err
	}
	at := now()
	window := peer.Outbound.QueueRetention()
	cutoff := at.Add(-window)
	if _, err := store.Expire(ctx, cutoff, outboundDeliveryBatch); err != nil {
		return false, err
	}
	entries, err := store.NewestEligible(ctx, cutoff, at, outboundDeliveryBatch)
	if err != nil || len(entries) == 0 {
		return false, err
	}
	attempt := outboundAttempt{
		server: s, link: link, store: store, now: now, window: window,
		counters: s.stats.ForPeer(peer.Name),
		retry:    make(map[string]queue.Entry),
	}
	defer func() {
		deliveryErr = errors.Join(deliveryErr, attempt.flushSettled(ctx), attempt.deferUnsettled(ctx))
		if deliveryErr != nil {
			connection.close()
		}
	}()

	for i, entry := range entries {
		raw, err := attempt.eligibleArticle(ctx, entry)
		if err != nil {
			return true, err
		}
		if raw == nil {
			continue
		}
		if err := s.connectOutbound(ctx, peer, now, connection); err != nil {
			return true, err
		}
		if connection.streaming {
			return true, attempt.deliverStreamingBatch(ctx, connection.client, entries[i:])
		}
		return true, attempt.deliverIHAVEBatch(ctx, connection, entries[i:])
	}
	return true, nil
}

// connectOutbound reuses a live connection, or dials and negotiates a new
// one. A downstream may close an idle feed at any time.
func (s *Service) connectOutbound(ctx context.Context, peer peers.Peer, now func() time.Time, connection *outboundConnection) error {
	if connection.client != nil {
		if connection.client.alive() {
			return nil
		}
		connection.close()
	}
	client, streaming, err := negotiateOutbound(ctx, s.site, *peer.Outbound)
	if err != nil {
		if ctx.Err() == nil {
			s.connections.failed(peer, err, now())
		}
		return err
	}
	s.connections.succeeded(peer)
	connection.client, connection.streaming = client, streaming
	return nil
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
	s := a.server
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
		if !s.flow.BeginOutbound(a.link, entry.Sequence) {
			return nil
		}
		a.retry[entry.MessageID] = entry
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
		s.flow.FinishOutbound(a.link, entry.Sequence)
		if err != nil {
			return err
		}
	}
	return nil
}

func (a *outboundAttempt) deferUnsettled(ctx context.Context) error {
	if len(a.retry) == 0 || ctx.Err() != nil {
		return nil
	}
	entries := make([]queue.Entry, 0, len(a.retry))
	for _, entry := range a.retry {
		entries = append(entries, entry)
	}
	for start := 0; start < len(entries); start += 128 {
		if err := a.store.Defer(ctx, entries[start:min(start+128, len(entries))], a.now().Add(outboundRetryDelay)); err != nil {
			return err
		}
	}
	return nil
}

// settle marks an entry as finished. It is removed from the queue at the
// next flush. If that fails, the entry stays queued and is offered again.
func (a *outboundAttempt) settle(entry queue.Entry) {
	delete(a.retry, entry.MessageID)
	a.settled = append(a.settled, entry)
}

func (a *outboundAttempt) flushSettled(ctx context.Context) error {
	if len(a.settled) == 0 {
		return nil
	}
	_, err := a.store.AckAll(ctx, a.settled)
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
		a.retry[entry.MessageID] = entry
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
		a.retry[entry.MessageID] = entry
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
				if !a.server.flow.BeginOutbound(a.link, o.entry.Sequence) {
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
			a.server.flow.FinishOutbound(a.link, entry.Sequence)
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
			a.retry[entry.MessageID] = entry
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
