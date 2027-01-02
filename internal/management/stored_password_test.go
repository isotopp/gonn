package management_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/management"
	"github.com/isotopp/gonn/internal/peers"
)

const storedPassword = "fixture-stored"

func registryOf(t *testing.T, peer peers.Peer) peers.Registry {
	t.Helper()
	registry, err := peers.NewRegistry([]peers.Peer{peer})
	if err != nil {
		t.Fatal(err)
	}
	return registry
}

// Whoever took over a session in the browser must not get a stored password: gonn sends
// it only where it went before, unless the password comes with the request.
func TestAStoredPasswordStaysWhereItIs(t *testing.T) {
	t.Parallel()
	stored := peers.Outbound{Address: "news.example.net:563", Username: "out", Password: storedPassword, TLSName: "feed.example.net", TLSCA: "ca.pem"}
	fed := registryOf(t, peers.Peer{Name: "feed", Outbound: &stored})
	set := func(registry peers.Registry, args ...string) (peers.Peer, error) {
		args = append([]string{"feed"}, args...)
		peer, err := management.OutboundPeer(registry, args)
		if err != nil {
			return peer, err
		}
		return peer, management.CheckOutboundFromWeb(registry, peer, args)
	}
	for what, args := range map[string][]string{
		"host":                    {"evil.example.net:563", "out", ""},
		"port":                    {"news.example.net:564", "out", ""},
		"host in capitals":        {"NEWS.example.net:563", "out", ""},
		"port with a zero":        {"news.example.net:0563", "out", ""},
		"only the host":           {"evil.example.net:563", "", ""},
		"login":                   {"news.example.net:563", "other", ""},
		"TLS mode":                {"", "", "", "tls-mode", "starttls"},
		"TLS name":                {"", "", "", "tls-name", "evil.example.net"},
		"TLS name in capitals":    {"", "", "", "tls-name", "FEED.example.net"},
		"no TLS name":             {"", "", "", "tls-name", ""},
		"TLS name, last of two":   {"", "", "", "tls-name", "feed.example.net", "tls-name", "evil.example.net"},
		"TLS name beside address": {"news.example.net:563", "out", "", "tls-name", "evil.example.net"},
	} {
		_, err := set(fed, args...)
		if err == nil || !strings.Contains(err.Error(), "password") || strings.Contains(err.Error(), storedPassword) {
			t.Errorf("another %s without the password: %v", what, err)
		}
		// With the password, and also with another one, it is not the stored one that goes.
		given := slices.Clone(args)
		given[2] = "fixture-given"
		if given[0] == "" {
			given[0] = stored.Address
		}
		if given[1] == "" {
			given[1] = stored.Username
		}
		if peer, err := set(fed, given...); err != nil || peer.Outbound.Password != "fixture-given" {
			t.Errorf("another %s with the password: %v", what, err)
		}
	}
	// The daemon reads the CA file, so that is refused in any case.
	for _, password := range []string{"", "fixture-given"} {
		if _, err := set(fed, stored.Address, "out", password, "tls-ca", "/etc/passwd"); err == nil || !strings.Contains(err.Error(), "--tls-ca") {
			t.Errorf("another CA file: %v", err)
		}
	}
	// What says the same as before, and what does not say where the password goes, needs none.
	for _, args := range [][]string{
		{"", "", "", "connections", "8", "path-identity", "news.example.net"},
		{stored.Address, "out", "", "tls-mode", "implicit", "tls-name", "feed.example.net", "tls-ca", "ca.pem", "connections", "8"},
	} {
		if peer, err := set(fed, args...); err != nil || peer.Outbound.Password != storedPassword || peer.Outbound.Connections != 8 {
			t.Errorf("%q: %v", args, err)
		}
	}

	// The password goes with its agreement, so none is left to be sent after another begins.
	for what, change := range map[string]func(peers.Registry, []string) (peers.Peer, error){
		"removed": func(r peers.Registry, args []string) (peers.Peer, error) {
			return management.PeerWithoutDirection(r, args, false)
		},
		"legacy and back": func(r peers.Registry, args []string) (peers.Peer, error) {
			peer, err := management.PeerWithoutDirection(r, args, false)
			if err != nil {
				return peer, err
			}
			peer, err = management.LegacyOutboundPeer(registryOf(t, peer), append(args, "address", "news.example.net"))
			if err != nil {
				return peer, err
			}
			return management.PeerWithoutLegacyDirection(registryOf(t, peer), args, false)
		},
	} {
		peer, err := change(fed, []string{"feed"})
		if err != nil || peer.Outbound != nil {
			t.Fatalf("%s: %+v, %v", what, peer.Outbound, err)
		}
		for _, address := range []string{"", stored.Address, "evil.example.net:563"} {
			if peer, err := set(registryOf(t, peer), address, address, ""); err == nil {
				t.Errorf("%s: set up again at %q without a password, as %+v", what, address, peer.Outbound)
			}
		}
	}
	// A legacy feed cannot begin beside the agreement either.
	if _, err := management.LegacyOutboundPeer(fed, []string{"feed", "address", "evil.example.net"}); err == nil {
		t.Error("a legacy feed took the place of one with a login")
	}
}

// A name with capitals is no other way to the peer.
func TestAPeerHasOneName(t *testing.T) {
	t.Parallel()
	fed := registryOf(t, peers.Peer{Name: "feed", Outbound: &peers.Outbound{Address: "news.example.net:563", Username: "out", Password: storedPassword}})
	if _, err := management.OutboundPeer(fed, []string{"Feed", "", "", ""}); err == nil {
		t.Error("Feed is feed")
	}
	peer, err := management.OutboundPeer(fed, []string{"Feed", "evil.example.net:563", "out", "fixture-given"})
	if err == nil {
		_, err = management.SavePeer(t.TempDir(), fed, peer)
	}
	if err == nil || !strings.Contains(err.Error(), "lowercase") {
		t.Errorf("a peer Feed: %v", err)
	}
}

// Path identities belong to the peer, and changing them needs no login again.
func TestWhatIsLeftOutStays(t *testing.T) {
	t.Parallel()
	feeds := registryOf(t, peers.Peer{Name: "feed", Inbound: &peers.Inbound{Username: "in", Verifier: "$argon2id$v=19$m=65536,t=3,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}})
	before, _ := feeds.Lookup("feed")
	peer, err := management.InboundPeer(feeds, []string{"feed", "", "", "path-identity", "news.example.net"})
	if err != nil || *peer.Inbound != *before.Inbound || !slices.Equal(peer.PathIdentities, []string{"news.example.net"}) {
		t.Errorf("%+v, %v", peer, err)
	}
	if _, err := management.InboundPeer(feeds, []string{"other", "", ""}); err == nil || !strings.Contains(err.Error(), "no inbound agreement") {
		t.Errorf("without an agreement: %v", err)
	}
	if peer, err := management.InboundPeer(feeds, []string{"feed", "other", ""}); err == nil {
		t.Errorf("another login without a password: %+v", peer.Inbound)
	}

	legacy, err := management.LegacyInboundPeer(peers.Registry{}, []string{"inn", "from", "192.0.2.1"})
	if err != nil {
		t.Fatal(err)
	}
	peer, err = management.LegacyInboundPeer(registryOf(t, legacy), []string{"inn", "path-identity", "news.example.net"})
	if err != nil || len(peer.Legacy.From) != 1 || !slices.Equal(peer.PathIdentities, []string{"news.example.net"}) {
		t.Errorf("%+v, %v", peer, err)
	}
	if _, err := management.LegacyInboundPeer(peers.Registry{}, []string{"inn"}); err == nil {
		t.Error("a legacy feed from nowhere")
	}
}

// A new feed can begin paused, so that nothing goes out before somebody has looked.
func TestAFeedCanBeginPaused(t *testing.T) {
	t.Parallel()
	peer, err := management.OutboundPeer(peers.Registry{}, []string{"feed", "news.example.net:563", "out", "fixture-given", "paused", "true"})
	if err != nil || !peer.OutboundPaused {
		t.Errorf("%+v, %v", peer, err)
	}
	peer, err = management.LegacyOutboundPeer(peers.Registry{}, []string{"feed", "address", "news.example.net", "paused", "true"})
	if err != nil || !peer.OutboundPaused {
		t.Errorf("legacy: %+v, %v", peer, err)
	}
	if _, err := management.OutboundPeer(peers.Registry{}, []string{"feed", "news.example.net:563", "out", "fixture-given", "paused", "no"}); err == nil {
		t.Error("paused can be no")
	}
}
