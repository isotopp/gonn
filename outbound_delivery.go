package main

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"gonn/internal/peers"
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
	for _, entry := range entries {
		if !entry.QueuedAt.After(time.Now().Add(-window)) {
			if _, err := store.Ack(ctx, entry); err != nil {
				return err
			}
			continue
		}
		raw, err := s.readOutboundArticle(ctx, entry.MessageID)
		if err != nil {
			return err
		}
		if raw == nil {
			if _, err := store.Ack(ctx, entry); err != nil {
				return err
			}
			continue
		}
		wire, err := outboundArticleBytes(raw, pathIdentity)
		if err != nil {
			slog.Warn("cannot forward retained article", "message-id", entry.MessageID, "error", err)
			if _, err := store.Ack(ctx, entry); err != nil {
				return err
			}
			continue
		}
		if client == nil {
			client, err = dialOutbound(ctx, s.site, *peer.Outbound)
			if err != nil {
				return err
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
