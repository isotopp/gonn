package main

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"gonn/internal/peers"
	"gonn/internal/queue"
	"gonn/internal/spool"
)

const (
	outboundPollInterval  = 500 * time.Millisecond
	outboundDeliveryBatch = 256
	outboundRetryDelay    = 2 * time.Second
	// An open connection waits this long for new work before closing.
	outboundIdleTime = 30 * time.Second
)

func (s *controlServer) startOutboundDelivery(ctx context.Context) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(outboundPollInterval)
		defer ticker.Stop()
		s.runOutboundDelivery(ctx, time.Now, ticker.C)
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

// outboundWakeups signal that a peer's queue has new work, so an idle
// delivery worker or the dispatcher does not wait for its next poll.
type outboundWakeups struct {
	mu    sync.Mutex
	peers map[string]chan struct{}
	any   chan struct{}
}

func (w *outboundWakeups) forPeer(name string) chan struct{} {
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

func (w *outboundWakeups) dispatcher() chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.any == nil {
		w.any = make(chan struct{}, 1)
	}
	return w.any
}

func (w *outboundWakeups) notify(name string) {
	for _, wake := range []chan struct{}{w.forPeer(name), w.dispatcher()} {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

func (s *controlServer) runOutboundDelivery(ctx context.Context, now func() time.Time, ticks <-chan time.Time) {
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
		s.mu.Lock()
		registry, enabled, pathIdentity := s.peers, s.cfg.Transit.Enabled, s.cfg.PathIdentity
		s.mu.Unlock()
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
			link := s.attachOutbound(ctx, peer.Name)
			if link == nil {
				continue
			}
			active[peer.Name] = true
			workers.Go(func() {
				result := completion{name: peer.Name}
				if err := s.deliverPeer(link, peer, pathIdentity, now); err != nil && link.ctx.Err() == nil {
					slog.Debug("outbound delivery attempt deferred", "peer", peer.Name, "error", err)
					result.backoff = outboundBackoff{agreement: *peer.Outbound, deadline: now().Add(outboundRetryDelay)}
				}
				s.detachOutbound(peer.Name, link)
				select {
				case finished <- result:
				case <-ctx.Done():
				}
			})
		}
	}
	wake := s.outboundWake.dispatcher()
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
// agreement or the site's path identity changes. A change ends the worker so
// the dispatcher starts a new one with the new settings.
func (s *controlServer) deliverPeer(link *outboundLink, peer peers.Peer, pathIdentity string, now func() time.Time) error {
	var connection outboundConnection
	defer connection.close()
	wake := s.outboundWake.forPeer(peer.Name)
	idleSince := time.Now()
	for {
		// A retiring link (pause or purge) ends the worker, and the
		// dispatcher attaches a fresh one once the peer may deliver again.
		if link.ctx.Err() != nil || !s.beginOutbound(link, 0) || !s.outboundCurrent(peer, pathIdentity) {
			return nil
		}
		worked, err := s.deliverPeerBatch(link, peer, pathIdentity, now, &connection)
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
		case <-link.ctx.Done():
			return nil
		case <-wake:
		case <-time.After(outboundPollInterval):
		}
	}
}

func (s *controlServer) outboundCurrent(peer peers.Peer, pathIdentity string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, found := s.peers.Lookup(peer.Name)
	return found && s.cfg.Transit.Enabled && s.cfg.PathIdentity == pathIdentity &&
		current.Outbound != nil && !current.OutboundPaused && *current.Outbound == *peer.Outbound
}

// An attempt tracks work offered to the peer and unsettled after a reply or
// transport error. Retry times are relative to the end of each bounded batch,
// so deferred work does not immediately refill the next batch. Settled
// entries are acknowledged together, once per streaming window or batch.
type outboundAttempt struct {
	server       *controlServer
	link         *outboundLink
	store        *queue.Store
	now          func() time.Time
	window       time.Duration
	pathIdentity string
	retry        map[string]queue.Entry
	settled      []queue.Entry
}

// deliverPeerBatch offers one batch of eligible entries and reports whether
// there were any. It dials or reuses the connection only when an entry
// still has a body to send.
func (s *controlServer) deliverPeerBatch(link *outboundLink, peer peers.Peer, pathIdentity string, now func() time.Time, connection *outboundConnection) (worked bool, deliveryErr error) {
	ctx := link.ctx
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
		server: s, link: link, store: store, now: now, window: window, pathIdentity: pathIdentity,
		retry: make(map[string]queue.Entry),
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
		if err := s.connectOutbound(ctx, peer, connection); err != nil {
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
func (s *controlServer) connectOutbound(ctx context.Context, peer peers.Peer, connection *outboundConnection) error {
	if connection.client != nil {
		if connection.client.alive() {
			return nil
		}
		connection.close()
	}
	client, err := dialOutbound(ctx, s.site, *peer.Outbound)
	if err != nil {
		return err
	}
	streaming, err := client.streaming()
	if err != nil {
		client.close()
		return err
	}
	connection.client, connection.streaming = client, streaming
	return nil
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
		if !s.beginOutbound(a.link, entry.Sequence) {
			return nil
		}
		a.retry[entry.MessageID] = entry
		result, err := connection.client.offerIHAVE(entry.MessageID, func() ([]byte, error) {
			// The body is already in memory: recheck only what can change.
			if offer, err := a.stillOffered(ctx, entry); err != nil || !offer {
				return nil, err
			}
			return wire, nil
		})
		if result == deliveryAborted {
			connection.close()
		}
		if err == nil && result != deliveryDeferred {
			a.settle(entry)
		}
		s.finishOutbound(a.link, entry.Sequence)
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
	wire, err := outboundArticleBytes(raw, a.pathIdentity)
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
	_, err := a.server.admission.history.Token(ctx, entry.MessageID)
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

func (a *outboundAttempt) deliverStreamingBatch(ctx context.Context, client *outboundClient, entries []queue.Entry) error {
	for start := 0; start < len(entries); start += outboundStreamWindow {
		if !a.server.beginOutbound(a.link, 0) {
			return nil
		}
		end := min(start+outboundStreamWindow, len(entries))
		if err := a.deliverStreamingWindow(ctx, client, entries[start:end]); err != nil {
			return err
		}
		if err := a.flushSettled(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (a *outboundAttempt) deliverStreamingWindow(ctx context.Context, client *outboundClient, entries []queue.Entry) error {
	offered := make(map[string]queue.Entry, len(entries))
	bodies := make(map[string][]byte, len(entries))
	var checks []string
	for _, entry := range entries {
		raw, err := a.eligibleArticle(ctx, entry)
		if err != nil {
			return err
		}
		if raw != nil {
			checks = append(checks, entry.MessageID)
			offered[entry.MessageID] = entry
			bodies[entry.MessageID] = raw
		}
	}
	if len(checks) == 0 || !a.server.beginOutbound(a.link, 0) {
		return nil
	}
	for id, entry := range offered {
		a.retry[id] = entry
	}
	if err := client.writeChecks(checks); err != nil {
		return err
	}
	wanted := make(map[string]bool, len(checks))
	if err := client.streamResponses("CHECK", checks, func(id string, code int) error {
		switch code {
		case 238:
			wanted[id] = true
		case 438:
			a.settle(offered[id])
		}
		return nil
	}); err != nil {
		return err
	}

	if err := client.conn.SetDeadline(time.Now().Add(outboundOfferTimeout)); err != nil {
		return err
	}
	var transfers []string
	for _, id := range checks {
		if !wanted[id] {
			continue
		}
		// Recheck retention after the downstream's reply before sending a body.
		offer, err := a.stillOffered(ctx, offered[id])
		if err != nil {
			return err
		}
		if !offer {
			continue
		}
		wire := a.wireArticle(offered[id], bodies[id])
		if wire == nil {
			continue
		}
		if !a.server.beginOutbound(a.link, offered[id].Sequence) {
			break
		}
		if err := client.command("TAKETHIS " + id); err != nil {
			return err
		}
		if err := client.article(wire); err != nil {
			return err
		}
		transfers = append(transfers, id)
	}
	return client.streamResponses("TAKETHIS", transfers, func(id string, _ int) error {
		a.settle(offered[id])
		a.server.finishOutbound(a.link, offered[id].Sequence)
		return nil
	})
}
