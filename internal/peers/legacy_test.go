package peers_test

import (
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/isotopp/gonn/internal/peers"
)

func sources(t *testing.T, entries ...string) []peers.LegacySource {
	t.Helper()
	var from []peers.LegacySource
	for _, entry := range entries {
		source, err := peers.ParseLegacySource(entry)
		if err != nil {
			t.Fatal(err)
		}
		from = append(from, source)
	}
	return from
}

func legacyPeer(t *testing.T, name string, from ...string) peers.Peer {
	t.Helper()
	return peers.Peer{Name: name, Legacy: &peers.Legacy{From: sources(t, from...)}}
}

func TestParseLegacySource(t *testing.T) {
	for _, c := range []struct{ entry, name, network string }{
		{"News.Example.COM.", "news.example.com", "invalid Prefix"},
		{"inn2", "inn2", "invalid Prefix"},
		{"4.example", "4.example", "invalid Prefix"},
		{"192.0.2.7", "", "192.0.2.7/32"},
		{"192.0.2.0/24", "", "192.0.2.0/24"},
		{"192.0.2.8/29", "", "192.0.2.8/29"},
		{"2001:DB8::7", "", "2001:db8::7/128"},
		{"2001:db8:1:2::/64", "", "2001:db8:1:2::/64"},
		// IPv4 in IPv6 form is the IPv4 address.
		{"::ffff:192.0.2.7", "", "192.0.2.7/32"},
		{"::ffff:192.0.2.0/120", "", "192.0.2.0/24"},
	} {
		source, err := peers.ParseLegacySource(c.entry)
		if err != nil || source.Name() != c.name || source.Network().String() != c.network {
			t.Errorf("%q is name %q, network %v, %v; want %q, %s", c.entry, source.Name(), source.Network(), err, c.name, c.network)
		}
		if again, err := peers.ParseLegacySource(source.String()); err != nil || again != source {
			t.Errorf("%q is written as %q, which reads as %v, %v", c.entry, source, again, err)
		}
	}
	for _, c := range []struct{ entry, want string }{
		{"192.0.2.0/23", "too wide"},
		{"0.0.0.0/0", "too wide"},
		{"2001:db8::/63", "too wide"},
		{"::ffff:192.0.2.0/119", "too wide"},
		{"::ffff:0:0/95", "not the start"},
		{"127.0.0.1", "loopback"},
		{"127.8.0.0/24", "loopback"},
		{"::1", "loopback"},
		{"::ffff:127.0.0.1", "loopback"},
		{"0.0.0.0", "unspecified"},
		{"::", "unspecified"},
		{"::/64", "unspecified"}, // It has ::1 in it.
		{"::ffff:0.0.0.0", "unspecified"},
		{"224.0.0.0/24", "multicast"},
		{"ff02::1", "multicast"},
		{"169.254.7.0/24", "link-local"},
		{"fe80::1", "link-local"},
		{"255.255.255.255", "broadcast"},
		{"255.255.255.0/24", "broadcast"},
		{"192.0.2.7/24", "use 192.0.2.0/24"},
		{"localhost", "this host itself"},
		{"news.LocalHost.", "this host itself"},
		{"", "is not a host name"},
		{"192.0.2.300", "is not a host name"},
		{"192.0.2", "is not a host name"},
		{"192.0.2.0/33", "is not a host name"},
		{"192.0.2.0/-1", "is not a host name"},
		{"fe80::1%en0", "is not a host name"},
		{"192.0.2.7:119", "is not a host name"},
		{"news example", "is not a host name"},
		{"news..example", "is not a host name"},
		{"-news.example", "is not a host name"},
		{"*.example", "is not a host name"},
		{strings.Repeat("a", 64) + ".example", "is not a host name"},
	} {
		if source, err := peers.ParseLegacySource(c.entry); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q gave %v, %v; want an error with %q", c.entry, source, err, c.want)
		}
	}
}

func TestParseLegacyAddress(t *testing.T) {
	for text, want := range map[string]string{
		"news.example.com":      "news.example.com:119",
		"news.example.com:1119": "news.example.com:1119",
		"192.0.2.1":             "192.0.2.1:119",
		"192.0.2.1:433":         "192.0.2.1:433",
		"2001:db8::1":           "[2001:db8::1]:119",
		"[2001:db8::1]":         "[2001:db8::1]:119",
		"[2001:db8::1]:433":     "[2001:db8::1]:433",
	} {
		host, port, err := peers.ParseLegacyAddress(text)
		outbound := peers.LegacyOutbound{Host: host, Port: port}
		if err != nil || outbound.Address() != want {
			t.Errorf("%q leads to %s, %v; want %s", text, outbound.Address(), err, want)
		}
		mustRegistry(t, peers.Peer{Name: "inn", Legacy: &peers.Legacy{Outbound: &outbound}})
	}
	for text, want := range map[string]string{
		"news.example.com:0": "port", "news.example.com:65536": "port", "news.example.com:nntp": "port",
		"news.example.com:": "port", "a:b:c": "host",
	} {
		if _, _, err := peers.ParseLegacyAddress(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q gave %v; want an error about the %s", text, err, want)
		}
	}
}

// The resolver gets a name with a dot at its end, and the operator sees it as it
// was given.
func TestDialAddress(t *testing.T) {
	for host, want := range map[string]string{
		"news.example.com":  "news.example.com.:119",
		"news.example.com.": "news.example.com.:119",
		"inn":               "inn:119", // It is meant to be found in the search domains.
		"192.0.2.1":         "192.0.2.1:119",
		"2001:db8::1":       "[2001:db8::1]:119",
		"fe80::1%eth0.100":  "[fe80::1%eth0.100]:119",
	} {
		outbound := peers.LegacyOutbound{Host: host}
		if got := outbound.DialAddress(); got != want {
			t.Errorf("%q is dialed as %s; want %s", host, got, want)
		}
		if got := outbound.Address(); got != net.JoinHostPort(host, "119") {
			t.Errorf("%q is shown as %s", host, got)
		}
		mustRegistry(t, peers.Peer{Name: "inn", Legacy: &peers.Legacy{Outbound: &outbound}})
	}
}

func TestRegistryRefusesAnInvalidLegacyPeer(t *testing.T) {
	login := validPeer("feed")
	out := func(change func(*peers.LegacyOutbound)) func(*peers.Peer) {
		return func(p *peers.Peer) {
			p.Legacy.Outbound = &peers.LegacyOutbound{Host: "news.example.com"}
			change(p.Legacy.Outbound)
		}
	}
	for _, c := range []struct {
		name   string
		change func(*peers.Peer)
		want   string
	}{
		{"an inbound login", func(p *peers.Peer) { p.Inbound = login.Inbound }, "NNTP login"},
		{"an outbound login", func(p *peers.Peer) { p.Outbound = login.Outbound }, "NNTP login"},
		{"no direction", func(p *peers.Peer) { p.Legacy = &peers.Legacy{} }, "connects from"},
		{"an empty source", func(p *peers.Peer) { p.Legacy.From = append(p.Legacy.From, peers.LegacySource{}) }, "empty"},
		{"no host", out(func(o *peers.LegacyOutbound) { o.Host = "" }), "host"},
		{"a host with a space", out(func(o *peers.LegacyOutbound) { o.Host = "news example" }), "host"},
		{"a host with a port", out(func(o *peers.LegacyOutbound) { o.Host = "news.example.com:119" }), "host"},
		{"a zone that no interface has", out(func(o *peers.LegacyOutbound) { o.Host = "fe80::1%en0\x1b[2J" }), "zone"},
		{"a zone with a space", out(func(o *peers.LegacyOutbound) { o.Host = "fe80::1%en0 is up" }), "zone"},
		{"a negative port", out(func(o *peers.LegacyOutbound) { o.Port = -1 }), "port"},
		{"a port too large", out(func(o *peers.LegacyOutbound) { o.Port = 65536 }), "port"},
		{"a negative queue window", out(func(o *peers.LegacyOutbound) { o.QueueWindow = -1 }), "queue-window"},
		{"too many connections", out(func(o *peers.LegacyOutbound) { o.Connections = 17 }), "range 1–16"},
	} {
		t.Run(c.name, func(t *testing.T) {
			peer := legacyPeer(t, "feed", "192.0.2.1")
			c.change(&peer)
			_, err := peers.NewRegistry([]peers.Peer{peer})
			if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "secret") {
				t.Errorf("NewRegistry error = %v; want one with %q", err, c.want)
			}
		})
	}
}

// An address belongs to one peer. Within a peer, entries may overlap.
func TestLegacySourcesOfTwoPeersDoNotOverlap(t *testing.T) {
	registry := mustRegistry(t,
		legacyPeer(t, "one", "news.example.com", "192.0.2.0/25", "192.0.2.7", "2001:db8::/64"), validPeer("login"))
	for entry, clash := range map[string]string{
		"NEWS.example.com":   "news.example.com",
		"192.0.2.7":          "192.0.2.0/25",
		"::ffff:192.0.2.100": "192.0.2.0/25",
		"192.0.2.0/24":       "192.0.2.0/25",
		"2001:db8::1:2:3":    "2001:db8::/64",
	} {
		_, err := registry.WithPeer(legacyPeer(t, "two", "198.51.100.1", entry))
		if err == nil || !strings.Contains(err.Error(), `of peer "two" overlaps`) || !strings.Contains(err.Error(), fmt.Sprintf(`%q of peer "one"`, clash)) {
			t.Errorf("%s gave %v; want an overlap with %s of peer one", entry, err, clash)
		}
	}
	if _, err := registry.WithPeer(legacyPeer(t, "two", "www.news.example.com", "192.0.2.128/25", "2001:db8:0:1::/64")); err != nil {
		t.Errorf("neighbours are refused: %v", err)
	}
	if _, err := registry.WithPeer(legacyPeer(t, "one", "192.0.2.0/24")); err != nil {
		t.Errorf("a peer overlaps with its own earlier entries: %v", err)
	}
}

func TestDirectionsOfALegacyPeer(t *testing.T) {
	in := legacyPeer(t, "in", "192.0.2.1")
	out := peers.Peer{Name: "out", Legacy: &peers.Legacy{Outbound: &peers.LegacyOutbound{Host: "news.example.com", QueueWindow: time.Hour, Connections: 2}}}
	in.InboundPaused, in.OutboundPaused = true, true
	out.InboundPaused, out.OutboundPaused = true, true
	registry := mustRegistry(t, in, out, validPeer("login"), peers.Peer{Name: "idle"})
	for _, c := range []struct {
		name                      string
		inbound, legacy, outbound bool
		window                    time.Duration
	}{
		{"in", true, true, false, 7 * 24 * time.Hour},
		{"out", false, false, true, time.Hour},
		{"login", true, false, true, 7 * 24 * time.Hour},
		{"idle", false, false, false, 7 * 24 * time.Hour},
	} {
		peer, _ := registry.Lookup(c.name)
		if peer.HasInbound() != c.inbound || peer.HasLegacyInbound() != c.legacy || peer.HasOutbound() != c.outbound || peer.QueueRetention() != c.window {
			t.Errorf("%s: inbound %v, legacy inbound %v, outbound %v, window %v", c.name, peer.HasInbound(), peer.HasLegacyInbound(), peer.HasOutbound(), peer.QueueRetention())
		}
		if c.name != "login" && (peer.InboundPaused != c.inbound || peer.OutboundPaused != c.outbound) {
			t.Errorf("%s: inbound paused %v, outbound paused %v", c.name, peer.InboundPaused, peer.OutboundPaused)
		}
	}
	// A peer that is looked up is a copy.
	peer, _ := registry.Lookup("out")
	peer.Legacy.Outbound.Host = "changed"
	if again, _ := registry.Lookup("out"); again.Legacy.Outbound.Host != "news.example.com" || again.Legacy.Outbound.ConnectionLimit() != 2 {
		t.Errorf("the registry's peer was changed through a copy: %+v", again.Legacy.Outbound)
	}
}

// The agreement of a legacy peer has no place for a login or for TLS, so the
// code that feeds such a peer has none to send.
func TestALegacyAgreementHoldsNoLogin(t *testing.T) {
	document := "from: [news.example.com, 192.0.2.0/28]\noutbound:\n  host: news.example.com\n  port: 433\n  queue-window: 48h0m0s\n  connections: 2\n"
	read := func(text string) (peers.Legacy, error) {
		var legacy peers.Legacy
		decoder := yaml.NewDecoder(strings.NewReader(text))
		decoder.KnownFields(true)
		err := decoder.Decode(&legacy)
		return legacy, err
	}
	if legacy, err := read(document); err != nil || legacy.Outbound.Address() != "news.example.com:433" || len(legacy.From) != 2 {
		t.Fatalf("read %+v, %v", legacy, err)
	}
	for _, key := range []string{"username", "password", "tls-mode", "tls-ca", "tls-name"} {
		if _, err := read(document + "  " + key + ": x\n"); err == nil {
			t.Errorf("an outbound legacy feed takes %s", key)
		}
	}
}
