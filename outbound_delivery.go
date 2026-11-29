package main

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"gonn/internal/peers"
	"gonn/internal/queue"
)

const (
	outboundPollInterval  = 500 * time.Millisecond
	outboundDeliveryBatch = 64
	outboundRetryDelay    = 2 * time.Second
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
				if err := s.deliverPeerBatch(link, peer, pathIdentity, now); err != nil && link.ctx.Err() == nil {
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
		}
	}
}

// An attempt tracks work offered to the peer and unsettled after a reply or
// transport error. Retry times are relative to the end of each bounded batch,
// so deferred work does not immediately refill the next batch.
type outboundAttempt struct {
	server       *controlServer
	link         *outboundLink
	store        *queue.Store
	now          func() time.Time
	window       time.Duration
	pathIdentity string
	retry        map[string]queue.Entry
}

func (s *controlServer) deliverPeerBatch(link *outboundLink, peer peers.Peer, pathIdentity string, now func() time.Time) (deliveryErr error) {
	ctx := link.ctx
	store, err := s.queues.existingForPeer(ctx, peer.Name)
	if err != nil || store == nil {
		return err
	}
	at := now()
	window := peer.Outbound.QueueRetention()
	cutoff := at.Add(-window)
	if _, err := store.Expire(ctx, cutoff, outboundDeliveryBatch); err != nil {
		return err
	}
	entries, err := store.NewestEligible(ctx, cutoff, at, outboundDeliveryBatch)
	if err != nil {
		return err
	}
	attempt := outboundAttempt{
		server: s, link: link, store: store, now: now, window: window, pathIdentity: pathIdentity,
		retry: make(map[string]queue.Entry),
	}
	defer func() {
		deliveryErr = errors.Join(deliveryErr, attempt.deferUnsettled(ctx))
	}()

	var client *outboundClient
	defer func() {
		if client != nil {
			client.close()
		}
	}()
	for i, entry := range entries {
		wire, err := attempt.prepareArticle(ctx, entry)
		if err != nil {
			return err
		}
		if wire == nil {
			continue
		}
		if client == nil {
			client, err = dialOutbound(ctx, s.site, *peer.Outbound)
			if err != nil {
				return err
			}
			streaming, err := client.streaming()
			if err != nil {
				return err
			}
			if streaming {
				return attempt.deliverStreamingBatch(ctx, client, entries[i:])
			}
		}
		if !s.beginOutbound(link, entry.Sequence) {
			return nil
		}
		attempt.retry[entry.MessageID] = entry
		result, err := client.offerIHAVE(entry.MessageID, func() ([]byte, error) {
			return attempt.prepareArticle(ctx, entry)
		})
		if result == deliveryAborted {
			client.close()
			client = nil
		}
		if err == nil && result != deliveryDeferred {
			err = attempt.settle(ctx, entry)
		}
		s.finishOutbound(link, entry.Sequence)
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
	return a.store.Defer(ctx, entries, a.now().Add(outboundRetryDelay))
}

func (a *outboundAttempt) settle(ctx context.Context, entry queue.Entry) error {
	_, err := a.store.Ack(ctx, entry)
	if err == nil {
		delete(a.retry, entry.MessageID)
	}
	return err
}

func (a *outboundAttempt) eligibleArticle(ctx context.Context, entry queue.Entry) ([]byte, error) {
	if !entry.QueuedAt.After(a.now().Add(-a.window)) {
		return nil, a.settle(ctx, entry)
	}
	raw, err := a.server.readOutboundArticle(ctx, entry.MessageID)
	if err != nil {
		a.retry[entry.MessageID] = entry
		return nil, err
	}
	if raw == nil {
		return nil, a.settle(ctx, entry)
	}
	return raw, nil
}

func (a *outboundAttempt) prepareArticle(ctx context.Context, entry queue.Entry) ([]byte, error) {
	raw, err := a.eligibleArticle(ctx, entry)
	if err != nil || raw == nil {
		return nil, err
	}
	wire, err := outboundArticleBytes(raw, a.pathIdentity)
	if err != nil {
		slog.Warn("cannot forward retained article", "message-id", entry.MessageID, "error", err)
		return nil, a.settle(ctx, entry)
	}
	return wire, nil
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
	}
	return nil
}

func (a *outboundAttempt) deliverStreamingWindow(ctx context.Context, client *outboundClient, entries []queue.Entry) error {
	offered := make(map[string]queue.Entry, len(entries))
	var checks []string
	for _, entry := range entries {
		raw, err := a.eligibleArticle(ctx, entry)
		if err != nil {
			return err
		}
		if raw != nil {
			checks = append(checks, entry.MessageID)
			offered[entry.MessageID] = entry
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
			return a.settle(ctx, offered[id])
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
		wire, err := a.prepareArticle(ctx, offered[id])
		if err != nil {
			return err
		}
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
		err := a.settle(ctx, offered[id])
		a.server.finishOutbound(a.link, offered[id].Sequence)
		return err
	})
}
