package peers_test

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/password"
	"github.com/isotopp/gonn/internal/peers"
)

// Hashing is slow (64 MiB Argon2id), so the tests share two verifiers.
var verifiers = sync.OnceValue(func() map[string]string {
	made := make(map[string]string)
	for _, secret := range []string{"inbound-secret", "management-secret"} {
		verifier, err := password.Hash(secret)
		if err != nil {
			panic(err)
		}
		made[secret] = verifier
	}
	return made
})

// validPeer has every part of a peer, each valid, so a case can break one.
func validPeer(name string) peers.Peer {
	v := verifiers()
	return peers.Peer{
		Name:            name,
		Inbound:         &peers.Inbound{Username: name + "-in", Verifier: v["inbound-secret"]},
		Outbound:        &peers.Outbound{Address: "news.example.net:563", Username: name + "-out", Password: "outbound-secret"},
		ManagementUsers: []peers.ManagementUser{{Username: name + "-admin", Verifier: v["management-secret"]}},
		PathIdentities:  []string{name + ".example"},
	}
}

func TestNewRegistryOfNoPeersIsEmpty(t *testing.T) {
	for _, registry := range []peers.Registry{{}, mustRegistry(t)} {
		if entries := registry.Entries(); len(entries) != 0 {
			t.Fatalf("Entries() = %v; want none", entries)
		}
		if _, found := registry.Lookup("any"); found {
			t.Fatal("Lookup found a peer in an empty registry")
		}
		if _, ok := registry.AuthenticateInbound("any", "inbound-secret"); ok {
			t.Fatal("an empty registry authenticated an inbound login")
		}
		if _, found := registry.ManagementCredential("any"); found {
			t.Fatal("an empty registry has a management credential")
		}
		if _, found := registry.Subscription("any"); found {
			t.Fatal("an empty registry has a subscription")
		}
	}
}

func TestNewRegistryKeepsEachPeerAndListsThemByName(t *testing.T) {
	inboundOnly := peers.Peer{Name: "up", Inbound: &peers.Inbound{Username: "up-in", Verifier: verifiers()["inbound-secret"]}}
	outboundOnly := peers.Peer{Name: "down", Outbound: &peers.Outbound{Address: "[2001:db8::1]:119", Username: "down-out", Password: "x", TLSMode: peers.OutboundStartTLS}}
	registry := mustRegistry(t, validPeer("zeta"), inboundOnly, outboundOnly, peers.Peer{Name: "0-bare"})

	var names []string
	for _, peer := range registry.Entries() {
		names = append(names, peer.Name)
	}
	if got := strings.Join(names, ","); got != "0-bare,down,up,zeta" {
		t.Fatalf("Entries() names = %s; want 0-bare,down,up,zeta", got)
	}
	down, found := registry.Lookup("down")
	if !found || down.Inbound != nil || down.Outbound == nil || down.Outbound.Address != "[2001:db8::1]:119" {
		t.Fatalf("Lookup(down) = %+v, %v", down, found)
	}
}

func TestRegistryReturnsCopiesOfItsPeers(t *testing.T) {
	entry := validPeer("feed")
	registry := mustRegistry(t, entry)

	// Changing the entries passed in does not change the registry.
	entry.Inbound.Username = "changed"
	entry.Outbound.Address = "changed:1"
	entry.ManagementUsers[0].Username = "changed"
	entry.PathIdentities[0] = "changed"

	peer, _ := registry.Lookup("feed")
	peer.PathIdentities[0] = "changed"
	peer.Inbound.Username = "changed"
	peer.Outbound.Address = "changed:1"
	peer.ManagementUsers[0].Username = "changed"
	listed := registry.Entries()[0]
	listed.Inbound.Username = "changed"
	listed.ManagementUsers[0].Username = "changed"

	again, _ := registry.Lookup("feed")
	if again.Inbound.Username != "feed-in" || again.Outbound.Address != "news.example.net:563" || again.ManagementUsers[0].Username != "feed-admin" || again.PathIdentities[0] != "feed.example" {
		t.Fatalf("the registry's peer was changed through a copy: %+v %+v %+v %q", again.Inbound, again.Outbound, again.ManagementUsers, again.PathIdentities)
	}
	if _, ok := registry.AuthenticateInbound("feed-in", "inbound-secret"); !ok {
		t.Fatal("the inbound login stopped working after its copies were changed")
	}
}

func TestNewRegistryRefusesAnInvalidPeer(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(*peers.Peer)
		want   string
	}{
		{"empty name", func(p *peers.Peer) { p.Name = "" }, "peer name"},
		{"uppercase name", func(p *peers.Peer) { p.Name = "Feed" }, "peer name"},
		{"name starting with a dot", func(p *peers.Peer) { p.Name = ".feed" }, "peer name"},
		{"name starting with dots", func(p *peers.Peer) { p.Name = "../outside" }, "peer name"},
		{"name with a slash", func(p *peers.Peer) { p.Name = "feed/x" }, "peer name"},
		{"name too long", func(p *peers.Peer) { p.Name = strings.Repeat("a", 129) }, "peer name"},
		{"inbound username", func(p *peers.Peer) { p.Inbound.Username = "has space" }, "inbound username"},
		{"inbound verifier", func(p *peers.Peer) { p.Inbound.Verifier = "plain-text" }, "Argon2id"},
		{"management username", func(p *peers.Peer) { p.ManagementUsers[0].Username = "" }, "management username"},
		{"management verifier", func(p *peers.Peer) { p.ManagementUsers[0].Verifier = "" }, "Argon2id"},
		{"tls mode", func(p *peers.Peer) { p.Outbound.TLSMode = "none" }, "tls-mode"},
		{"tls name", func(p *peers.Peer) { p.Outbound.TLSName = "news example" }, "TLS server name"},
		{"tls name with an escape", func(p *peers.Peer) { p.Outbound.TLSName = "news\x1b.example" }, "TLS server name"},
		{"tls name that turns the text round", func(p *peers.Peer) { p.Outbound.TLSName = "news\u202eexample" }, "TLS server name"},
		{"host with an escape", func(p *peers.Peer) { p.Outbound.Address = "news\x1b.example:563" }, "must have a host"},
		{"host that turns the text round", func(p *peers.Peer) { p.Outbound.Address = "news\u202e.example:563" }, "must have a host"},
		{"queue window", func(p *peers.Peer) { p.Outbound.QueueWindow = -time.Nanosecond }, "queue-window"},
		{"too many connections", func(p *peers.Peer) { p.Outbound.Connections = 17 }, "range 1–16"},
		{"negative connections", func(p *peers.Peer) { p.Outbound.Connections = -1 }, "range 1–16"},
		{"outbound username", func(p *peers.Peer) { p.Outbound.Username = "" }, "outbound username"},
		{"address without port", func(p *peers.Peer) { p.Outbound.Address = "news.example.net" }, "address"},
		{"address without host", func(p *peers.Peer) { p.Outbound.Address = ":563" }, "address"},
		{"host with a space", func(p *peers.Peer) { p.Outbound.Address = "news example:563" }, "address"},
		{"named port", func(p *peers.Peer) { p.Outbound.Address = "news.example.net:nntps" }, "port"},
		{"port zero", func(p *peers.Peer) { p.Outbound.Address = "news.example.net:0" }, "port"},
		{"port too large", func(p *peers.Peer) { p.Outbound.Address = "news.example.net:65536" }, "port"},
		{"outbound password", func(p *peers.Peer) { p.Outbound.Password = "two\nlines" }, "password"},
		{"path identity", func(p *peers.Peer) { p.PathIdentities = []string{"news.example.net", "news!example"} }, "path identity"},
		{"empty path identity", func(p *peers.Peer) { p.PathIdentities = []string{""} }, "path identity"},
	} {
		t.Run(c.name, func(t *testing.T) {
			peer := validPeer("feed")
			c.change(&peer)
			_, err := peers.NewRegistry([]peers.Peer{validPeer("other"), peer})
			if err == nil {
				t.Fatal("NewRegistry accepted the peer")
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("NewRegistry error %q does not mention %q", err, c.want)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatalf("NewRegistry error %q shows a secret", err)
			}
		})
	}
}

func TestNewRegistryAcceptsTheLimitsOfEachField(t *testing.T) {
	peer := validPeer(strings.Repeat("a", 127) + "_")
	peer.Outbound.Address = "news.example.net:65535"
	peer.Outbound.TLSMode = peers.OutboundImplicit
	peer.Outbound.TLSName = "news.example.net"
	peer.Outbound.QueueWindow = time.Nanosecond
	peer.Outbound.Connections = 16
	one := validPeer("one")
	one.Outbound.Connections = 1
	mustRegistry(t, peer, one, peers.Peer{Name: "a.b-c_d"}, peers.Peer{Name: "9"})
}

func TestNewRegistryRefusesNamesUsedTwice(t *testing.T) {
	v := verifiers()["inbound-secret"]
	sharedInbound := validPeer("second")
	sharedInbound.Inbound.Username = "first-in"
	inboundAsManagement := validPeer("second")
	inboundAsManagement.ManagementUsers[0].Username = "first-in"
	managementAsInbound := validPeer("second")
	managementAsInbound.Inbound.Username = "first-admin"
	twoManagementUsers := validPeer("second")
	twoManagementUsers.ManagementUsers = append(twoManagementUsers.ManagementUsers, peers.ManagementUser{Username: "second-admin", Verifier: v})
	ownInboundAsManagement := validPeer("second")
	ownInboundAsManagement.ManagementUsers[0].Username = "second-in"

	for _, c := range []struct {
		name   string
		second peers.Peer
		want   string
	}{
		{"peer name", validPeer("first"), `peer "first" is configured more than once`},
		{"inbound username", sharedInbound, `inbound username "first-in" is already used by peer "first"`},
		{"inbound username as management user", inboundAsManagement, `management username "first-in" is already used by peer "first"`},
		{"management user as inbound username", managementAsInbound, `management username "first-admin" is already used by peer "first"`},
		{"management user within a peer", twoManagementUsers, `management username "second-admin" is already used by peer "second"`},
		// An inbound login is also its peer's management login.
		{"own inbound username as management user", ownInboundAsManagement, `management username "second-in" is already used by peer "second"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := peers.NewRegistry([]peers.Peer{validPeer("first"), c.second})
			if err == nil || err.Error() != c.want {
				t.Fatalf("NewRegistry error = %v; want %s", err, c.want)
			}
		})
	}
}

func TestWithPeerReplacesOrAddsOnePeer(t *testing.T) {
	original := mustRegistry(t, validPeer("first"), validPeer("second"))

	renamed := validPeer("first")
	renamed.Inbound.Username = "first-renamed"
	next, err := original.WithPeer(renamed)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := next.AuthenticateInbound("first-in", "inbound-secret"); ok {
		t.Fatal("the replaced peer's old inbound login still works")
	}
	if id, ok := next.AuthenticateInbound("first-renamed", "inbound-secret"); !ok || id.Peer != "first" {
		t.Fatalf("the replacing peer's inbound login = %+v, %v", id, ok)
	}
	if _, ok := next.AuthenticateInbound("second-in", "inbound-secret"); !ok {
		t.Fatal("WithPeer lost the other peer")
	}
	// The old snapshot is unchanged.
	if _, ok := original.AuthenticateInbound("first-in", "inbound-secret"); !ok {
		t.Fatal("WithPeer changed the registry it was called on")
	}

	added, err := next.WithPeer(peers.Peer{Name: "third"})
	if err != nil {
		t.Fatal(err)
	}
	if n := len(added.Entries()); n != 3 {
		t.Fatalf("after adding a peer there are %d; want 3", n)
	}

	clash := validPeer("third")
	clash.Inbound.Username = "second-in"
	if _, err := next.WithPeer(clash); err == nil || !strings.Contains(err.Error(), "already used") {
		t.Fatalf("WithPeer accepted a used inbound username: %v", err)
	}
	if _, err := next.WithPeer(peers.Peer{Name: "Bad"}); err == nil {
		t.Fatal("WithPeer accepted an invalid peer")
	}
	if n := len(next.Entries()); n != 2 {
		t.Fatalf("refused WithPeer calls changed the registry: %d peers", n)
	}
}

// A pause belongs to the agreement of its direction: it stays when the
// agreement changes, and ends when the agreement is removed, also when
// management users, Path identities and a subscription keep the peer.
func TestAPauseEndsWithItsAgreement(t *testing.T) {
	paused := validPeer("feed")
	paused.InboundPaused, paused.OutboundPaused = true, true
	paused.Subscription = peers.Subscription{Allowed: "comp.*", Requested: "comp.*"}

	for _, c := range []struct {
		name              string
		change            func(*peers.Peer)
		inbound, outbound bool
	}{
		{"new inbound login", func(p *peers.Peer) {
			p.Inbound = &peers.Inbound{Username: "feed-new", Verifier: verifiers()["management-secret"]}
		}, true, true},
		{"new outbound agreement", func(p *peers.Peer) {
			p.Outbound = &peers.Outbound{Address: "new.example.net:119", Username: "new", Password: "new", Connections: 8}
		}, true, true},
		{"no inbound", func(p *peers.Peer) { p.Inbound = nil }, false, true},
		{"no outbound", func(p *peers.Peer) { p.Outbound = nil }, true, false},
		{"neither", func(p *peers.Peer) { p.Inbound, p.Outbound = nil, nil }, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			check := func(when string, registry peers.Registry) {
				t.Helper()
				got, found := registry.Lookup("feed")
				if !found || got.InboundPaused != c.inbound || got.OutboundPaused != c.outbound {
					t.Errorf("%s: found %v, inbound paused %v, outbound paused %v; want %v, %v",
						when, found, got.InboundPaused, got.OutboundPaused, c.inbound, c.outbound)
				}
				if len(got.ManagementUsers) != 1 || len(got.PathIdentities) != 1 || got.Subscription.Allowed != "comp.*" {
					t.Errorf("%s: the rest of the peer changed: %+v", when, got)
				}
			}
			registry := mustRegistry(t, paused)
			peer, _ := registry.Lookup("feed")
			c.change(&peer)
			changed, err := registry.WithPeer(peer)
			if err != nil {
				t.Fatal(err)
			}
			check("after the change", changed)

			peer, _ = changed.Lookup("feed")
			whole := validPeer("feed")
			peer.Inbound, peer.Outbound = whole.Inbound, whole.Outbound
			again, err := changed.WithPeer(peer)
			if err != nil {
				t.Fatal(err)
			}
			check("with both agreements again", again)
		})
	}
}

func TestAuthenticateInboundNamesThePeer(t *testing.T) {
	registry := mustRegistry(t, validPeer("first"), validPeer("second"))
	if id, ok := registry.AuthenticateInbound("second-in", "inbound-secret"); !ok || id.Peer != "second" || id.Username != "second-in" {
		t.Fatalf("AuthenticateInbound = %+v, %v", id, ok)
	}
	for _, c := range []struct{ username, secret string }{
		{"second-in", "wrong"},
		{"second-in", ""},
		{"second-admin", "management-secret"}, // a management user is not an inbound login
		{"second-out", "outbound-secret"},     // nor is the outbound login
		{"unknown", "inbound-secret"},
	} {
		if id, ok := registry.AuthenticateInbound(c.username, c.secret); ok || id != (peers.FeedIdentity{}) {
			t.Errorf("AuthenticateInbound(%q, %q) = %+v, %v; want no identity", c.username, c.secret, id, ok)
		}
	}
}

func TestManagementCredentialCoversInboundAndManagementLogins(t *testing.T) {
	registry := mustRegistry(t, validPeer("feed"))
	for _, c := range []struct{ username, secret string }{
		{"feed-in", "inbound-secret"},
		{"feed-admin", "management-secret"},
	} {
		credential, found := registry.ManagementCredential(c.username)
		if !found || credential.Peer != "feed" || credential.Username != c.username {
			t.Fatalf("ManagementCredential(%q) = %+v, %v", c.username, credential, found)
		}
		if !credential.Verify(c.secret) {
			t.Errorf("%s: the right secret does not verify", c.username)
		}
		if credential.Verify("wrong") {
			t.Errorf("%s: a wrong secret verifies", c.username)
		}
	}
	if credential, found := registry.ManagementCredential("feed-in"); !found || credential.Verify("management-secret") {
		t.Error("the inbound login verifies with the management user's secret")
	}
	credential, found := registry.ManagementCredential("feed-out")
	if found || credential != (peers.ManagementCredential{}) {
		t.Fatalf("the outbound login is a management credential: %+v", credential)
	}
	if credential.Verify("outbound-secret") || credential.Verify("") {
		t.Fatal("the zero credential verifies")
	}
}

func TestSubscriptionIsKeptWithItsPeer(t *testing.T) {
	effective, err := peers.CompileEffectiveSubscription("comp.*", "comp.lang.go")
	if err != nil {
		t.Fatal(err)
	}
	peer := validPeer("feed")
	peer.Subscription = peers.Subscription{Allowed: "comp.*", Requested: "comp.lang.go", Effective: effective}
	registry := mustRegistry(t, peer, peers.Peer{Name: "plain"})

	got, found := registry.Subscription("feed")
	if !found || got.Allowed != "comp.*" || got.Requested != "comp.lang.go" || !got.Effective.Match("comp.lang.go") || got.Effective.Match("comp.lang.c") {
		t.Fatalf("Subscription(feed) = %+v, %v", got, found)
	}
	plain, found := registry.Subscription("plain")
	if !found || plain.Effective.Match("comp.lang.go") {
		t.Fatalf("a peer without a subscription selects groups: %+v, %v", plain, found)
	}
}

func TestCompileEffectiveSubscriptionNamesTheBadPolicy(t *testing.T) {
	if _, err := peers.CompileEffectiveSubscription("comp.*,bad..name", "comp.*"); err == nil || !strings.HasPrefix(err.Error(), "allowed groups:") {
		t.Fatalf("bad allowed policy: %v", err)
	}
	if _, err := peers.CompileEffectiveSubscription("comp.*", "Bad Name"); err == nil || !strings.HasPrefix(err.Error(), "requested groups:") {
		t.Fatalf("bad requested policy: %v", err)
	}
	policy, err := peers.CompileEffectiveSubscription("comp.*", "")
	if err != nil {
		t.Fatal(err)
	}
	if allowed, requested := policy.Patterns(); allowed != "comp.*" || requested != "" {
		t.Fatalf("Patterns() = %q, %q", allowed, requested)
	}
	if policy.Match("comp.lang.go") {
		t.Fatal("an empty requested policy selects a group")
	}
	var zero peers.EffectiveSubscription
	if zero.MatchAny([]string{"comp.lang.go"}) || zero.MatchAny(nil) {
		t.Fatal("the zero subscription selects a group")
	}
}

func TestQueueRetentionDefaultsToSevenDays(t *testing.T) {
	if got := (peers.Outbound{}).QueueRetention(); got != 7*24*time.Hour {
		t.Fatalf("default retention = %v; want 168h", got)
	}
	if got := (peers.Outbound{QueueWindow: time.Hour}).QueueRetention(); got != time.Hour {
		t.Fatalf("retention = %v; want 1h", got)
	}
}

func TestConnectionLimitDefaultsToFour(t *testing.T) {
	if got := (peers.Outbound{}).ConnectionLimit(); got != 4 {
		t.Fatalf("default connection limit = %d; want 4", got)
	}
	if got := (peers.Outbound{Connections: 9}).ConnectionLimit(); got != 9 {
		t.Fatalf("connection limit = %d; want 9", got)
	}
}

func mustRegistry(t *testing.T, entries ...peers.Peer) peers.Registry {
	t.Helper()
	registry, err := peers.NewRegistry(entries)
	if err != nil {
		t.Fatal(err)
	}
	return registry
}

// TestIdentitiesDefaultToThePeerName checks the identities the loop check
// looks for in Path (RFC 5537 section 3.6): the configured list, or else
// the peer's name.
func TestIdentitiesDefaultToThePeerName(t *testing.T) {
	if got := (peers.Peer{Name: "feed"}).Identities(); len(got) != 1 || got[0] != "feed" {
		t.Fatalf("Identities() without a list = %q; want the peer name", got)
	}
	listed := peers.Peer{Name: "feed", PathIdentities: []string{"news.example.net", "old.example.net"}}
	if got := listed.Identities(); len(got) != 2 || got[0] != "news.example.net" || got[1] != "old.example.net" {
		t.Fatalf("Identities() with a list = %q; want the list alone", got)
	}
}
