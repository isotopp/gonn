package weblogin_test

import (
	"net/http"
	"net/netip"
	"testing"

	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/weblogin"
)

// The address comes from X-Forwarded-For only through trusted proxies, read
// from the right, so that nothing a client writes there itself counts.
func TestClientAddress(t *testing.T) {
	t.Parallel()
	networks := func(texts ...string) []netip.Prefix {
		var list []netip.Prefix
		for _, text := range texts {
			list = append(list, netip.MustParsePrefix(text))
		}
		return list
	}
	trusted := networks("10.0.0.0/8", "2001:db8:1::/48", "fe80::/10")
	for _, c := range []struct {
		name      string
		trusted   []netip.Prefix
		remote    string
		forwarded []string
		want      string
	}{
		{"no header", trusted, "10.0.0.1:4000", nil, "10.0.0.1"},
		{"no trusted proxies", nil, "10.0.0.1:4000", []string{"192.0.2.7"}, "10.0.0.1"},
		{"forged by a client", trusted, "198.51.100.1:4000", []string{"192.0.2.7"}, "198.51.100.1"},
		{"one proxy", trusted, "10.0.0.1:4000", []string{"192.0.2.7"}, "192.0.2.7"},
		{"a forged entry before the proxy's", trusted, "10.0.0.1:4000", []string{"203.0.113.9, 192.0.2.7"}, "192.0.2.7"},
		{"a forged trusted entry", trusted, "10.0.0.1:4000", []string{"10.0.0.9, 192.0.2.7"}, "192.0.2.7"},
		{"two proxies", trusted, "10.0.0.1:4000", []string{"203.0.113.9, 192.0.2.7, 10.0.0.2"}, "192.0.2.7"},
		{"several header lines", trusted, "10.0.0.1:4000", []string{"203.0.113.9", "192.0.2.7", "10.0.0.2"}, "192.0.2.7"},
		{"all trusted", trusted, "10.0.0.1:4000", []string{"10.0.0.3, 10.0.0.2"}, "10.0.0.3"},
		{"empty entries", trusted, "10.0.0.1:4000", []string{"192.0.2.7, ,", ""}, "192.0.2.7"},
		{"not an address", trusted, "10.0.0.1:4000", []string{"192.0.2.7, unknown, 10.0.0.2"}, "10.0.0.2"},
		{"with a port", trusted, "10.0.0.1:4000", []string{"192.0.2.7:5000"}, "192.0.2.7"},
		{"IPv6", trusted, "[2001:db8:1::1]:4000", []string{"2001:db8:2::7"}, "2001:db8:2::7"},
		{"IPv6 in brackets", trusted, "[2001:db8:1::1]:4000", []string{"[2001:db8:2::7]"}, "2001:db8:2::7"},
		{"IPv6 with a port", trusted, "[2001:db8:1::1]:4000", []string{"[2001:db8:2::7]:5000"}, "2001:db8:2::7"},
		{"a proxy with a zone", trusted, "[fe80::1%en0]:4000", []string{"192.0.2.7"}, "192.0.2.7"},
		{"a client with a zone", nil, "[fe80::1%en0]:4000", nil, "fe80::1"},
		{"IPv4-mapped addresses", trusted, "[::ffff:10.0.0.1]:4000", []string{"::ffff:192.0.2.7, ::ffff:10.0.0.2"}, "192.0.2.7"},
	} {
		t.Run(c.name, func(t *testing.T) {
			gate := weblogin.New(loginguard.New(loginguard.Options{}, nil, nil), nil)
			gate.SetTrustedProxies(c.trusted)
			r := &http.Request{RemoteAddr: c.remote, Header: http.Header{"X-Forwarded-For": c.forwarded}}
			if got := gate.ClientAddress(r).String(); got != c.want {
				t.Errorf("client address = %s; want %s", got, c.want)
			}
		})
	}
}
