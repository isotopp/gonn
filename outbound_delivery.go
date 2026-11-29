package main

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"gonn/internal/peers"
	"gonn/internal/queue"
)

const (
	outboundPollInterval  = 500 * time.Millisecond
	outboundDeliveryBatch = 64
)

func (s *controlServer) startOutboundDelivery(ctx context.Context) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.runOutboundDelivery(ctx)
	}()
	return func() {
		cancel()
		<-done
	}
}

func (s *controlServer) runOutboundDelivery(ctx context.Context) {
	ticker := time.NewTicker(outboundPollInterval)
	defer ticker.Stop()
	var workers sync.WaitGroup
	defer workers.Wait()
	active := make(map[string]bool)
	finished := make(chan string)

	dispatch := func() {
		s.mu.Lock()
		registry, enabled, pathIdentity := s.peers, s.cfg.Transit.Enabled, s.cfg.PathIdentity
		s.mu.Unlock()
		if !enabled {
			return
		}
		for _, peer := range registry.Entries() {
			if peer.Outbound == nil || active[peer.Name] {
				continue
			}
			active[peer.Name] = true
			workers.Go(func() {
				if err := s.deliverPeerBatch(ctx, peer, pathIdentity); err != nil && ctx.Err() == nil {
					slog.Debug("outbound delivery attempt deferred", "peer", peer.Name, "error", err)
				}
				select {
				case finished <- peer.Name:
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
		case name := <-finished:
			delete(active, name)
		case <-ticker.C:
			dispatch()
		}
	}
}

func (s *controlServer) deliverPeerBatch(ctx context.Context, peer peers.Peer, pathIdentity string) error {
	store, err := s.queues.existingForPeer(ctx, peer.Name)
	if err != nil || store == nil {
		return err
	}
	window := peer.Outbound.QueueRetention()
	cutoff := time.Now().Add(-window)
	if _, err := store.Expire(ctx, cutoff, outboundDeliveryBatch); err != nil {
		return err
	}
	entries, err := store.Newest(ctx, cutoff, outboundDeliveryBatch)
	if err != nil {
		return err
	}
	var client *outboundClient
	defer func() {
		if client != nil {
			client.close()
		}
	}()
	for i, entry := range entries {
		wire, err := s.prepareOutboundArticle(ctx, store, entry, window, pathIdentity)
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
				return s.deliverStreamingBatch(ctx, client, store, entries[i:], window, pathIdentity)
			}
		}
		result, err := client.offerIHAVE(entry.MessageID, wire)
		if err != nil {
			return err
		}
		if result != deliveryDeferred {
			if _, err := store.Ack(ctx, entry); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *controlServer) eligibleOutboundArticle(ctx context.Context, store *queue.Store, entry queue.Entry, window time.Duration) ([]byte, error) {
	if !entry.QueuedAt.After(time.Now().Add(-window)) {
		_, err := store.Ack(ctx, entry)
		return nil, err
	}
	raw, err := s.readOutboundArticle(ctx, entry.MessageID)
	if err == nil && raw == nil {
		_, err = store.Ack(ctx, entry)
	}
	return raw, err
}

func (s *controlServer) prepareOutboundArticle(ctx context.Context, store *queue.Store, entry queue.Entry, window time.Duration, pathIdentity string) ([]byte, error) {
	raw, err := s.eligibleOutboundArticle(ctx, store, entry, window)
	if err != nil || raw == nil {
		return nil, err
	}
	wire, err := outboundArticleBytes(raw, pathIdentity)
	if err != nil {
		slog.Warn("cannot forward retained article", "message-id", entry.MessageID, "error", err)
		_, err = store.Ack(ctx, entry)
		return nil, err
	}
	return wire, nil
}

func (s *controlServer) deliverStreamingBatch(ctx context.Context, client *outboundClient, store *queue.Store, entries []queue.Entry, window time.Duration, pathIdentity string) error {
	for start := 0; start < len(entries); start += outboundStreamWindow {
		end := min(start+outboundStreamWindow, len(entries))
		if err := s.deliverStreamingWindow(ctx, client, store, entries[start:end], window, pathIdentity); err != nil {
			return err
		}
	}
	return nil
}

func (s *controlServer) deliverStreamingWindow(ctx context.Context, client *outboundClient, store *queue.Store, entries []queue.Entry, window time.Duration, pathIdentity string) error {
	offered := make(map[string]queue.Entry, len(entries))
	var checks []string
	for _, entry := range entries {
		raw, err := s.eligibleOutboundArticle(ctx, store, entry, window)
		if err != nil {
			return err
		}
		if raw != nil {
			checks = append(checks, entry.MessageID)
			offered[entry.MessageID] = entry
		}
	}
	if len(checks) == 0 {
		return nil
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
			_, err := store.Ack(ctx, offered[id])
			return err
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
		wire, err := s.prepareOutboundArticle(ctx, store, offered[id], window, pathIdentity)
		if err != nil {
			return err
		}
		if wire == nil {
			continue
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
		_, err := store.Ack(ctx, offered[id])
		return err
	})
}
