package peerflow_test

import (
	"context"
	"strings"
	"testing"

	"gonn/internal/peerflow"
	"gonn/internal/peers"
)

// verifier is a well-formed Argon2id verifier. The registry only parses it;
// nothing here logs in.
const verifier = "$argon2id$v=19$m=65536,t=3,p=1$" +
	"AAAAAAAAAAAAAAAAAAAAAA$" +
	"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

// peer returns a peer with agreements in the directions named by in and
// out.
func peer(name string, in, out bool) peers.Peer {
	p := peers.Peer{Name: name}
	if in {
		p.Inbound = &peers.Inbound{Username: name + "-in", Verifier: verifier}
	}
	if out {
		p.Outbound = &peers.Outbound{Address: "127.0.0.1:119", Username: name + "-out", Password: "fixture"}
	}
	return p
}

func registry(t *testing.T, entries ...peers.Peer) peers.Registry {
	t.Helper()
	r, err := peers.NewRegistry(entries)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// closer is a fake session: it counts how often the Flow interrupts it.
type closer struct{ calls int }

func (c *closer) close() { c.calls++ }

func wantError(t *testing.T, err error, fragment string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), fragment) {
		t.Fatalf("error = %v, want one containing %q", err, fragment)
	}
}

func TestAttachInboundNeedsAnActiveInboundAgreement(t *testing.T) {
	paused := peer("paused", true, true)
	paused.InboundPaused = true
	flow := peerflow.New(registry(t, peer("feed", true, false), peer("sink", false, true), paused))

	session := &closer{}
	link := flow.AttachInbound("feed", session.close)
	if link == nil {
		t.Fatal("a peer with an inbound agreement got no link")
	}
	if !flow.BeginInbound(link, false) || !flow.BeginInbound(link, true) {
		t.Fatal("an attached session may not start a transaction")
	}
	flow.FinishInbound(link)
	if session.calls != 0 {
		t.Fatalf("an active session was closed %d times", session.calls)
	}

	for _, name := range []string{"unknown", "sink", "paused"} {
		if flow.AttachInbound(name, (&closer{}).close) != nil {
			t.Errorf("peer %q got an inbound link", name)
		}
	}
}

func TestPublishClosesIdleInboundSessionsOfRetiredPeers(t *testing.T) {
	flow := peerflow.New(registry(t, peer("gone", true, false), peer("paused", true, false), peer("kept", true, false), peer("lost", true, true)))
	sessions := map[string]*closer{}
	links := map[string]*peerflow.InboundLink{}
	for _, name := range []string{"gone", "paused", "kept", "lost"} {
		sessions[name] = &closer{}
		links[name] = flow.AttachInbound(name, sessions[name].close)
	}
	// A probe is not an article transfer, so it does not hold the session open.
	if !flow.BeginInbound(links["paused"], false) {
		t.Fatal("probe refused")
	}

	paused := peer("paused", true, false)
	paused.InboundPaused = true
	flow.Publish(registry(t, paused, peer("kept", true, false), peer("lost", false, true)))

	for name, want := range map[string]int{"gone": 1, "paused": 1, "lost": 1, "kept": 0} {
		if got := sessions[name].calls; got != want {
			t.Errorf("session of %q closed %d times, want %d", name, got, want)
		}
		if got := flow.BeginInbound(links[name], true); got != (want == 0) {
			t.Errorf("session of %q may begin = %v after publish", name, got)
		}
	}
}

func TestRetiredInboundSessionClosesWhenItsLastTransferEnds(t *testing.T) {
	r := registry(t, peer("feed", true, false))
	flow := peerflow.New(r)
	session := &closer{}
	link := flow.AttachInbound("feed", session.close)
	for range 2 {
		if !flow.BeginInbound(link, true) {
			t.Fatal("transfer refused")
		}
	}

	paused := peer("feed", true, false)
	paused.InboundPaused = true
	flow.Publish(registry(t, paused))
	if session.calls != 0 {
		t.Fatal("a session with transfers in progress was closed")
	}
	if flow.BeginInbound(link, true) || flow.BeginInbound(link, false) {
		t.Fatal("a retiring session may start a transaction")
	}

	// Resuming the peer does not lift the fence of a retiring session.
	flow.Publish(r)
	if flow.BeginInbound(link, true) {
		t.Fatal("a retiring session may start a transfer after the peer resumed")
	}

	flow.FinishInbound(link)
	if session.calls != 0 {
		t.Fatal("the session closed while a transfer was still in progress")
	}
	flow.FinishInbound(link)
	if session.calls != 1 {
		t.Fatalf("session closed %d times after its last transfer, want 1", session.calls)
	}

	if flow.AttachInbound("feed", (&closer{}).close) == nil {
		t.Fatal("a new session of the resumed peer got no link")
	}
}

func TestDetachedInboundSessionIsNotClosedByPublish(t *testing.T) {
	flow := peerflow.New(registry(t, peer("feed", true, false)))
	session := &closer{}
	flow.DetachInbound(flow.AttachInbound("feed", session.close))

	flow.Publish(registry(t))
	if session.calls != 0 {
		t.Fatal("publish closed a session that had ended")
	}
}

func TestAttachOutboundNeedsAnActiveOutboundAgreementAndNoWorker(t *testing.T) {
	paused := peer("paused", true, true)
	paused.OutboundPaused = true
	flow := peerflow.New(registry(t, peer("sink", false, true), peer("feed", true, false), paused))

	link := flow.AttachOutbound(t.Context(), "sink")
	if link == nil {
		t.Fatal("a peer with an outbound agreement got no worker link")
	}
	if err := link.Context().Err(); err != nil {
		t.Fatalf("a new worker's context ended: %v", err)
	}
	if !flow.BeginOutbound(link, 0) || !flow.BeginOutbound(link, 7) {
		t.Fatal("an attached worker may not start a transaction")
	}
	flow.FinishOutbound(link, 7)

	for _, name := range []string{"unknown", "feed", "paused", "sink"} {
		if flow.AttachOutbound(t.Context(), name) != nil {
			t.Errorf("peer %q got a worker link", name)
		}
	}
}

func TestOutboundContextFollowsItsParentAndDetach(t *testing.T) {
	flow := peerflow.New(registry(t, peer("sink", false, true)))

	parent, cancel := context.WithCancel(t.Context())
	link := flow.AttachOutbound(parent, "sink")
	cancel()
	if link.Context().Err() == nil {
		t.Fatal("the worker's context outlived its parent")
	}
	flow.DetachOutbound("sink", link)

	link = flow.AttachOutbound(t.Context(), "sink")
	if link == nil {
		t.Fatal("no worker could attach after the last one detached")
	}
	flow.DetachOutbound("sink", link)
	if link.Context().Err() == nil {
		t.Fatal("detaching did not end the worker's context")
	}
}

func TestPublishRetiresOutboundWorkersOfRetiredPeers(t *testing.T) {
	flow := peerflow.New(registry(t, peer("gone", false, true), peer("paused", false, true), peer("lost", true, true), peer("kept", false, true)))
	links := map[string]*peerflow.OutboundLink{}
	for _, name := range []string{"gone", "paused", "lost", "kept"} {
		links[name] = flow.AttachOutbound(t.Context(), name)
	}
	// An offer probe does not hold the worker's context open.
	if !flow.BeginOutbound(links["paused"], 0) {
		t.Fatal("probe refused")
	}

	paused := peer("paused", false, true)
	paused.OutboundPaused = true
	flow.Publish(registry(t, paused, peer("lost", true, false), peer("kept", false, true)))

	for name, active := range map[string]bool{"gone": false, "paused": false, "lost": false, "kept": true} {
		if ended := links[name].Context().Err() != nil; ended == active {
			t.Errorf("worker of %q: context ended = %v after publish", name, ended)
		}
		if got := flow.BeginOutbound(links[name], 1); got != active {
			t.Errorf("worker of %q may begin = %v after publish", name, got)
		}
	}
}

func TestRetiredOutboundWorkerKeepsItsContextWhileTransferring(t *testing.T) {
	r := registry(t, peer("sink", false, true))
	flow := peerflow.New(r)
	link := flow.AttachOutbound(t.Context(), "sink")
	if !flow.BeginOutbound(link, 3) {
		t.Fatal("transfer refused")
	}

	paused := peer("sink", false, true)
	paused.OutboundPaused = true
	flow.Publish(registry(t, paused))
	if link.Context().Err() != nil {
		t.Fatal("retiring ended the context of a worker with a transfer in progress")
	}
	if flow.BeginOutbound(link, 4) || flow.BeginOutbound(link, 0) {
		t.Fatal("a retiring worker may start a transaction")
	}

	// Resuming the peer does not lift the fence, and the worker still holds
	// the peer's slot until it detaches.
	flow.Publish(r)
	if flow.BeginOutbound(link, 4) {
		t.Fatal("a retiring worker may start a transfer after the peer resumed")
	}
	if flow.AttachOutbound(t.Context(), "sink") != nil {
		t.Fatal("a second worker attached while the retiring one is still attached")
	}

	flow.FinishOutbound(link, 3)
	flow.DetachOutbound("sink", link)
	if flow.AttachOutbound(t.Context(), "sink") == nil {
		t.Fatal("no worker could attach after the retired one detached")
	}
}
