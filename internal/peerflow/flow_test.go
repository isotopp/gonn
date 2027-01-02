package peerflow_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/isotopp/gonn/internal/peerflow"
	"github.com/isotopp/gonn/internal/peers"
)

// verifier is a well-formed Argon2id verifier. The registry only parses it;
// nothing here logs in.
const verifier = "$argon2id$v=19$m=65536,t=3,p=1$" +
	"AAAAAAAAAAAAAAAAAAAAAA$" +
	"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

// otherVerifier is one of another password.
var otherVerifier = strings.Replace(verifier, "AAAA", "BBBB", 1)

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

// login is what logging in as a peer of that name from peer gives.
func login(name string) peers.FeedIdentity {
	return peer(name, true, false).FeedIdentity()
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
	link := flow.AttachInbound(login("feed"), session.close)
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
		if flow.AttachInbound(login(name), (&closer{}).close) != nil {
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
		links[name] = flow.AttachInbound(login(name), sessions[name].close)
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

// A new name or password ends the sessions of the old one. Any other change of
// the peer, or none, leaves them alone.
func TestPublishClosesTheInboundSessionsOfAnOldLogin(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*peers.Peer)
		ends   bool
	}{
		{"nothing", func(*peers.Peer) {}, false},
		{"password", func(p *peers.Peer) { p.Inbound.Verifier = otherVerifier }, true},
		{"username", func(p *peers.Peer) { p.Inbound.Username = "renamed" }, true},
		{"outbound password", func(p *peers.Peer) { p.Outbound.Password = "changed" }, false},
		{"path identity", func(p *peers.Peer) { p.PathIdentities = []string{"news.example"} }, false},
		{"management login", func(p *peers.Peer) {
			p.ManagementUsers = []peers.ManagementUser{{Username: "staff", Verifier: verifier}}
		}, false},
		{"outbound pause", func(p *peers.Peer) { p.OutboundPaused = true }, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			other := peer("other", true, false)
			before, after := peer("feed", true, true), peer("feed", true, true)
			test.change(&after)
			flow := peerflow.New(registry(t, before, other))
			idle, busy, others := &closer{}, &closer{}, &closer{}
			idleLink := flow.AttachInbound(before.FeedIdentity(), idle.close)
			busyLink := flow.AttachInbound(before.FeedIdentity(), busy.close)
			flow.AttachInbound(other.FeedIdentity(), others.close)
			if !flow.BeginInbound(busyLink, true) {
				t.Fatal("transfer refused")
			}

			flow.Publish(registry(t, after, other))
			want := 0
			if test.ends {
				want = 1
			}
			if idle.calls != want || busy.calls != 0 || others.calls != 0 {
				t.Errorf("closed %d idle, %d busy and %d sessions of another peer; want %d, 0 and 0", idle.calls, busy.calls, others.calls, want)
			}
			if flow.BeginInbound(idleLink, true) == test.ends || flow.BeginInbound(busyLink, false) == test.ends {
				t.Error("a session of an old login may go on, or one of the present login may not")
			}
			flow.FinishInbound(busyLink)
			if busy.calls != want {
				t.Errorf("the busy session was closed %d times after its transfer; want %d", busy.calls, want)
			}
		})
	}
}

// Who was checked against the old password just before the change comes too late.
func TestAttachInboundRefusesAnOldLogin(t *testing.T) {
	before, after := peer("feed", true, false), peer("feed", true, false)
	after.Inbound.Verifier = otherVerifier
	flow := peerflow.New(registry(t, before))
	flow.Publish(registry(t, after))
	if flow.AttachInbound(before.FeedIdentity(), (&closer{}).close) != nil {
		t.Error("a login with the old password got a link")
	}
	if flow.AttachInbound(after.FeedIdentity(), (&closer{}).close) == nil {
		t.Error("a login with the new password got no link")
	}
}

func TestRetiredInboundSessionClosesWhenItsLastTransferEnds(t *testing.T) {
	r := registry(t, peer("feed", true, false))
	flow := peerflow.New(r)
	session := &closer{}
	link := flow.AttachInbound(login("feed"), session.close)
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

	if flow.AttachInbound(login("feed"), (&closer{}).close) == nil {
		t.Fatal("a new session of the resumed peer got no link")
	}
}

func TestDetachedInboundSessionIsNotClosedByPublish(t *testing.T) {
	flow := peerflow.New(registry(t, peer("feed", true, false)))
	session := &closer{}
	flow.DetachInbound(flow.AttachInbound(login("feed"), session.close))

	flow.Publish(registry(t))
	if session.calls != 0 {
		t.Fatal("publish closed a session that had ended")
	}
}

func TestAttachOutboundNeedsAnActiveOutboundAgreementAndNoWorker(t *testing.T) {
	paused := peer("paused", true, true)
	paused.OutboundPaused = true
	flow := peerflow.New(registry(t, peer("sink", false, true), peer("feed", true, false), paused))

	link := flow.AttachOutbound(t.Context(), "sink", peerflow.Login)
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
		if flow.AttachOutbound(t.Context(), name, peerflow.Login) != nil {
			t.Errorf("peer %q got a worker link", name)
		}
	}
}

func TestOutboundContextFollowsItsParentAndDetach(t *testing.T) {
	flow := peerflow.New(registry(t, peer("sink", false, true)))

	parent, cancel := context.WithCancel(t.Context())
	link := flow.AttachOutbound(parent, "sink", peerflow.Login)
	cancel()
	if link.Context().Err() == nil {
		t.Fatal("the worker's context outlived its parent")
	}
	flow.DetachOutbound("sink", link)

	link = flow.AttachOutbound(t.Context(), "sink", peerflow.Login)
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
		links[name] = flow.AttachOutbound(t.Context(), name, peerflow.Login)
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
	link := flow.AttachOutbound(t.Context(), "sink", peerflow.Login)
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
	if flow.AttachOutbound(t.Context(), "sink", peerflow.Login) != nil {
		t.Fatal("a second worker attached while the retiring one is still attached")
	}

	flow.FinishOutbound(link, 3)
	flow.DetachOutbound("sink", link)
	if flow.AttachOutbound(t.Context(), "sink", peerflow.Login) == nil {
		t.Fatal("no worker could attach after the retired one detached")
	}
}

func TestStatusReportsThePeerAndItsQueuedArticlesInTransfer(t *testing.T) {
	flow := peerflow.New(registry(t, peer("sink", true, true), peer("idle", false, true)))
	link := flow.AttachOutbound(t.Context(), "sink", peerflow.Login)
	for _, sequence := range []int64{0, 5, 9} {
		flow.BeginOutbound(link, sequence)
	}
	flow.FinishOutbound(link, 9)

	got, inFlight, found := flow.Status("sink")
	if !found || got.Name != "sink" || got.Inbound == nil || got.Outbound == nil {
		t.Fatalf("Status(sink) = %+v, found %v", got, found)
	}
	if !slices.Equal(inFlight, []int64{5}) {
		t.Fatalf("in transfer = %v, want [5]", inFlight)
	}

	if _, inFlight, found := flow.Status("idle"); !found || len(inFlight) != 0 {
		t.Fatalf("Status(idle): found %v, in transfer %v", found, inFlight)
	}
	if _, _, found := flow.Status("unknown"); found {
		t.Fatal("Status found an unknown peer")
	}
}

func TestPauseSetsTheNamedDirections(t *testing.T) {
	flow := peerflow.New(registry(t, peer("both", true, true)))
	for _, tc := range []struct {
		args              []string
		pause             bool
		inbound, outbound bool
	}{
		{[]string{"both"}, true, true, true},
		{[]string{"both", "all"}, true, true, true},
		{[]string{"both", "inbound"}, true, true, false},
		{[]string{"both", "outbound"}, true, false, true},
		{[]string{"both"}, false, false, false},
	} {
		got, err := flow.Pause(tc.args, tc.pause)
		if err != nil {
			t.Fatalf("Pause(%q, %v): %v", tc.args, tc.pause, err)
		}
		if got.Name != "both" || got.InboundPaused != tc.inbound || got.OutboundPaused != tc.outbound {
			t.Errorf("Pause(%q, %v) = inbound paused %v, outbound paused %v; want %v, %v",
				tc.args, tc.pause, got.InboundPaused, got.OutboundPaused, tc.inbound, tc.outbound)
		}
	}

	// Pause only computes the peer; the caller saves and publishes it.
	if current, _, _ := flow.Status("both"); current.InboundPaused || current.OutboundPaused {
		t.Fatal("Pause changed the published registry")
	}

	// A paused peer resumes in one direction while staying paused in the other.
	paused := peer("both", true, true)
	paused.InboundPaused, paused.OutboundPaused = true, true
	flow.Publish(registry(t, paused))
	got, err := flow.Pause([]string{"both", "inbound"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.InboundPaused || !got.OutboundPaused {
		t.Fatalf("resume inbound = inbound paused %v, outbound paused %v", got.InboundPaused, got.OutboundPaused)
	}
}

func TestPauseRejectsBadArguments(t *testing.T) {
	flow := peerflow.New(registry(t, peer("both", true, true)))
	for _, tc := range []struct {
		args     []string
		fragment string
	}{
		{nil, "expected a peer name"},
		{[]string{"both", "inbound", "extra"}, "expected a peer name"},
		{[]string{"unknown"}, `unknown peer "unknown"`},
		{[]string{"both", "sideways"}, `unknown peer direction "sideways"`},
	} {
		_, err := flow.Pause(tc.args, true)
		wantError(t, err, tc.fragment)
	}
}

func TestPurgeKeepsTheWorkerAwayUntilItEnds(t *testing.T) {
	flow := peerflow.New(registry(t, peer("sink", false, true)))
	link := flow.AttachOutbound(t.Context(), "sink", peerflow.Login)
	flow.BeginOutbound(link, 11)

	got, inFlight, err := flow.BeginPurge("sink")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "sink" || !slices.Equal(inFlight, []int64{11}) {
		t.Fatalf("BeginPurge = %q, in transfer %v; want sink, [11]", got.Name, inFlight)
	}
	if flow.BeginOutbound(link, 12) {
		t.Fatal("the worker may start a transfer during a purge")
	}
	if link.Context().Err() != nil {
		t.Fatal("the purge ended the context of a worker with a transfer in progress")
	}

	flow.FinishOutbound(link, 11)
	flow.DetachOutbound("sink", link)
	if flow.AttachOutbound(t.Context(), "sink", peerflow.Login) != nil {
		t.Fatal("a worker attached during a purge")
	}

	flow.EndPurge("sink")
	link = flow.AttachOutbound(t.Context(), "sink", peerflow.Login)
	if link == nil {
		t.Fatal("no worker could attach after the purge ended")
	}
	if !flow.BeginOutbound(link, 12) {
		t.Fatal("a new worker may not start a transfer after the purge")
	}
}

func TestPurgeEndsTheContextOfAnIdleWorker(t *testing.T) {
	flow := peerflow.New(registry(t, peer("sink", false, true)))
	link := flow.AttachOutbound(t.Context(), "sink", peerflow.Login)

	_, inFlight, err := flow.BeginPurge("sink")
	if err != nil {
		t.Fatal(err)
	}
	if len(inFlight) != 0 {
		t.Fatalf("in transfer = %v, want none", inFlight)
	}
	if link.Context().Err() == nil {
		t.Fatal("the purge left an idle worker's context running")
	}
}

func TestBeginPurgeRejectsUnknownPeersAndASecondPurge(t *testing.T) {
	flow := peerflow.New(registry(t, peer("sink", false, true)))

	_, _, err := flow.BeginPurge("unknown")
	wantError(t, err, `unknown peer "unknown"`)

	if _, _, err := flow.BeginPurge("sink"); err != nil {
		t.Fatal(err)
	}
	_, _, err = flow.BeginPurge("sink")
	wantError(t, err, `purge for peer "sink" is already in progress`)

	flow.EndPurge("sink")
	if _, _, err := flow.BeginPurge("sink"); err != nil {
		t.Fatalf("a purge after the last one ended: %v", err)
	}
}

// TestPublishFencesConcurrentTransfers runs transfers on both links while a
// publish pauses the peer: no transfer begins after Publish returns, and the
// inbound session closes once, when its last transfer ends.
func TestPublishFencesConcurrentTransfers(t *testing.T) {
	flow := peerflow.New(registry(t, peer("both", true, true)))
	var closes atomic.Int32
	in := flow.AttachInbound(login("both"), func() { closes.Add(1) })
	out := flow.AttachOutbound(t.Context(), "both", peerflow.Login)

	var published atomic.Bool
	var late atomic.Int32
	var wg sync.WaitGroup
	for worker := range 8 {
		wg.Go(func() {
			for i := range 200 {
				sequence := int64(worker*1000 + i + 1)
				after := published.Load()
				if flow.BeginInbound(in, true) {
					if after {
						late.Add(1)
					}
					flow.FinishInbound(in)
				}
				if flow.BeginOutbound(out, sequence) {
					if after {
						late.Add(1)
					}
					flow.FinishOutbound(out, sequence)
				}
			}
		})
	}
	paused := peer("both", true, true)
	paused.InboundPaused, paused.OutboundPaused = true, true
	flow.Publish(registry(t, paused))
	published.Store(true)
	wg.Wait()

	if n := late.Load(); n != 0 {
		t.Fatalf("%d transfers began after Publish returned", n)
	}
	if n := closes.Load(); n != 1 {
		t.Fatalf("inbound session closed %d times, want 1", n)
	}
	if _, inFlight, _ := flow.Status("both"); len(inFlight) != 0 {
		t.Fatalf("still in transfer: %v", inFlight)
	}
}

func TestPauseNeedsAnAgreement(t *testing.T) {
	flow := peerflow.New(registry(t, peer("sink", false, true), peer("idle", false, false)))
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"sink", "inbound"}, `peer "sink" has no inbound agreement to pause`},
		{[]string{"idle", "outbound"}, `peer "idle" has no outbound agreement to pause`},
		{[]string{"idle"}, `peer "idle" has no agreement to pause`},
	} {
		if _, err := flow.Pause(tc.args, true); err == nil || err.Error() != tc.want {
			t.Errorf("Pause(%q) = %v, want %q", tc.args, err, tc.want)
		}
		if _, err := flow.Pause(tc.args, false); err != nil {
			t.Errorf("resume %q = %v, want no error", tc.args, err)
		}
	}
	if _, err := flow.Pause([]string{"sink"}, true); err != nil {
		t.Errorf("Pause with one agreement: %v", err)
	}
}

// legacy returns a legacy peer with both directions.
func legacy(t *testing.T, name string) peers.Peer {
	t.Helper()
	source, err := peers.ParseLegacySource("192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	return peers.Peer{Name: name, Legacy: &peers.Legacy{
		From: []peers.LegacySource{source}, Outbound: &peers.LegacyOutbound{Host: "news.example.com"},
	}}
}

// attach registers an inbound session of either kind. The address of a legacy
// one is always the peer's.
func attach(flow *peerflow.Flow, name string, kind peerflow.Kind, close func()) *peerflow.InboundLink {
	if kind == peerflow.Legacy {
		return flow.AttachLegacyInbound(name, func() bool { return true }, close)
	}
	return flow.AttachInbound(login(name), close)
}

func TestALegacyPeerIsPausedLikeAnyOther(t *testing.T) {
	flow := peerflow.New(registry(t, legacy(t, "inn")))
	session := &closer{}
	attach(flow, "inn", peerflow.Legacy, session.close)
	worker := flow.AttachOutbound(t.Context(), "inn", peerflow.Legacy)
	for _, direction := range []string{"inbound", "outbound", "all"} {
		paused, err := flow.Pause([]string{"inn", direction}, true)
		if err != nil || paused.InboundPaused != (direction != "outbound") || paused.OutboundPaused != (direction != "inbound") {
			t.Errorf("pause %s = inbound %v, outbound %v, %v", direction, paused.InboundPaused, paused.OutboundPaused, err)
		}
	}
	paused := legacy(t, "inn")
	paused.InboundPaused, paused.OutboundPaused = true, true
	flow.Publish(registry(t, paused))
	if session.calls != 1 || worker.Context().Err() == nil {
		t.Errorf("after a pause, the session was closed %d times, the worker ended with %v", session.calls, worker.Context().Err())
	}
}

// A reload can turn a login into a legacy agreement, or back, in one step.
// The links of the old kind end, and none attaches any more.
func TestLinksEndWhenThePeerChangesItsKind(t *testing.T) {
	for _, c := range []struct {
		name          string
		before, after peers.Peer
		old, new      peerflow.Kind
	}{
		{"to legacy", peer("inn", true, true), legacy(t, "inn"), peerflow.Login, peerflow.Legacy},
		{"to a login", legacy(t, "inn"), peer("inn", true, true), peerflow.Legacy, peerflow.Login},
	} {
		t.Run(c.name, func(t *testing.T) {
			flow := peerflow.New(registry(t, c.before))
			session := &closer{}
			if attach(flow, "inn", c.new, session.close) != nil || flow.AttachOutbound(t.Context(), "inn", c.new) != nil {
				t.Fatal("a link attached under an agreement the peer does not have")
			}
			in, out := attach(flow, "inn", c.old, session.close), flow.AttachOutbound(t.Context(), "inn", c.old)
			if in == nil || out == nil {
				t.Fatal("no link under the agreement the peer has")
			}
			flow.Publish(registry(t, c.before))
			if session.calls != 0 || out.Context().Err() != nil {
				t.Fatal("links ended although nothing changed")
			}

			// A transfer in progress may finish.
			if !flow.BeginInbound(in, true) {
				t.Fatal("transfer refused")
			}
			flow.Publish(registry(t, c.after))
			if session.calls != 0 || out.Context().Err() == nil || flow.BeginInbound(in, false) || flow.BeginOutbound(out, 0) {
				t.Errorf("after the change, the session was closed %d times, the worker ended with %v", session.calls, out.Context().Err())
			}
			flow.FinishInbound(in)
			if session.calls != 1 {
				t.Errorf("the session was closed %d times after its transfer; want 1", session.calls)
			}
			flow.DetachInbound(in)
			flow.DetachOutbound("inn", out)
			if attach(flow, "inn", c.old, session.close) != nil || flow.AttachOutbound(t.Context(), "inn", c.old) != nil {
				t.Error("a link of the old kind attached")
			}
			if attach(flow, "inn", c.new, session.close) == nil || flow.AttachOutbound(t.Context(), "inn", c.new) == nil {
				t.Error("no link of the new kind attached")
			}
		})
	}
}

// A change of a legacy peer's sources ends the sessions whose address they do
// not cover, after a transfer in progress. Without such a change, an address
// that is not the peer's any more, as after a change in the DNS, ends nothing.
func TestLegacySessionsEndWithTheirSource(t *testing.T) {
	before := legacy(t, "inn")
	other, err := peers.ParseLegacySource("192.0.2.2")
	if err != nil {
		t.Fatal(err)
	}
	after := legacy(t, "inn")
	after.Legacy.From = []peers.LegacySource{other}
	flow := peerflow.New(registry(t, before))

	if flow.AttachLegacyInbound("inn", func() bool { return false }, func() {}) != nil {
		t.Fatal("a session attached whose address is not the peer's any more")
	}
	covered := true
	moved, busy, kept := &closer{}, &closer{}, &closer{}
	flow.AttachLegacyInbound("inn", func() bool { return covered }, moved.close)
	link := flow.AttachLegacyInbound("inn", func() bool { return covered }, busy.close)
	flow.AttachLegacyInbound("inn", func() bool { return true }, kept.close)
	if !flow.BeginInbound(link, true) {
		t.Fatal("transfer refused")
	}

	covered = false
	flow.Publish(registry(t, before, peer("new", true, false)))
	if moved.calls != 0 || busy.calls != 0 {
		t.Fatal("a session ended although the peer's sources are the same")
	}
	flow.Publish(registry(t, after))
	if moved.calls != 1 || busy.calls != 0 || kept.calls != 0 {
		t.Errorf("sessions closed: moved %d, busy %d, kept %d; want 1, 0, 0", moved.calls, busy.calls, kept.calls)
	}
	if flow.BeginInbound(link, false) {
		t.Error("a session may go on from an address that is not the peer's any more")
	}
	flow.FinishInbound(link)
	if busy.calls != 1 {
		t.Errorf("the busy session was closed %d times after its transfer; want 1", busy.calls)
	}
}

// A legacy session that is busy while its peer gets a login ends after its transfer,
// also if the peer is a legacy peer again by then.
func TestLegacySessionInTransferWhileItsPeerHasALogin(t *testing.T) {
	before := registry(t, legacy(t, "inn"))
	flow := peerflow.New(before)
	session := &closer{}
	link := attach(flow, "inn", peerflow.Legacy, session.close)
	if !flow.BeginInbound(link, true) {
		t.Fatal("transfer refused")
	}
	flow.Publish(registry(t, peer("inn", true, true)))
	flow.Publish(before)
	if session.calls != 0 || flow.BeginInbound(link, true) {
		t.Errorf("the session was closed %d times during its transfer, or may begin another", session.calls)
	}
	flow.FinishInbound(link)
	if session.calls != 1 {
		t.Errorf("the session was closed %d times after its transfer; want 1", session.calls)
	}
	if attach(flow, "inn", peerflow.Legacy, func() {}) == nil {
		t.Error("no new session attached")
	}
}

// Remove waits for no transfer, but its caller can wait for the worker. The links of
// other peers go on.
func TestRemoveEndsTheLinksOfAPeerAtOnce(t *testing.T) {
	flow := peerflow.New(registry(t, peer("gone", true, true), peer("kept", true, true)))
	idle, busy, kept := &closer{}, &closer{}, &closer{}
	idleLink := flow.AttachInbound(login("gone"), idle.close)
	busyLink := flow.AttachInbound(login("gone"), busy.close)
	keptLink := flow.AttachInbound(login("kept"), kept.close)
	worker := flow.AttachOutbound(t.Context(), "gone", peerflow.Login)
	keptWorker := flow.AttachOutbound(t.Context(), "kept", peerflow.Login)
	if !flow.BeginInbound(busyLink, true) || !flow.BeginOutbound(worker, 1) {
		t.Fatal("transfer refused")
	}

	done := flow.Remove("gone")
	if idle.calls != 1 || busy.calls != 1 || worker.Context().Err() == nil {
		t.Errorf("the idle session was closed %d times, the busy one %d times, the worker ended with %v", idle.calls, busy.calls, worker.Context().Err())
	}
	if flow.BeginInbound(idleLink, false) || flow.BeginInbound(busyLink, false) || flow.BeginOutbound(worker, 0) {
		t.Error("a link of the removed peer may go on")
	}
	select {
	case <-done:
		t.Error("the worker counts as gone before it has detached")
	default:
	}
	flow.DetachOutbound("gone", worker)
	for what, done := range map[string]<-chan struct{}{"with a worker": done, "without a worker": flow.Remove("gone")} {
		select {
		case <-done:
		default:
			t.Errorf("%s: nothing says that the worker is gone", what)
		}
	}
	if kept.calls != 0 || keptWorker.Context().Err() != nil || !flow.BeginInbound(keptLink, false) || !flow.BeginOutbound(keptWorker, 0) {
		t.Error("the links of another peer ended")
	}
}
