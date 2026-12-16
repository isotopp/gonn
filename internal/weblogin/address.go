package weblogin

import (
	"net/http"
	"net/netip"
	"slices"
	"strings"
)

// SetTrustedProxies sets the networks whose X-Forwarded-For header counts
// (web.trusted-proxies). It applies to requests read after the call.
func (g *Gate) SetTrustedProxies(networks []netip.Prefix) {
	networks = slices.Clone(networks)
	g.proxies.Store(&networks)
}

// ClientAddress is the address a request comes from, without a zone: that of
// its connection, unless a trusted proxy made it. Then it is the last address
// in X-Forwarded-For that is not a trusted proxy's. Each proxy adds the
// address it was called from at the end, so what stands before that may be
// the client's invention. An entry that is no address ends the search, and
// the proxy that passed it on counts as the client.
func (g *Gate) ClientAddress(r *http.Request) netip.Addr {
	remote, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	client := plain(remote.Addr())
	var proxies []netip.Prefix
	if networks := g.proxies.Load(); networks != nil {
		proxies = *networks
	}
	trusted := func(addr netip.Addr) bool {
		return slices.ContainsFunc(proxies, func(network netip.Prefix) bool { return network.Contains(addr) })
	}
	// Several header lines mean the same as one with all their entries.
	for _, line := range slices.Backward(r.Header.Values("X-Forwarded-For")) {
		for more := true; more; {
			if !trusted(client) {
				return client
			}
			entry := line
			if comma := strings.LastIndexByte(line, ','); comma >= 0 {
				line, entry = line[:comma], line[comma+1:]
			} else {
				more = false
			}
			entry = strings.TrimSpace(entry)
			if entry == "" {
				continue
			}
			addr, ok := parseForwarded(entry)
			if !ok {
				return client
			}
			client = addr
		}
	}
	return client
}

// parseForwarded reads an entry of X-Forwarded-For. Some proxies add the
// port, or put an IPv6 address in brackets.
func parseForwarded(entry string) (netip.Addr, bool) {
	if withPort, err := netip.ParseAddrPort(entry); err == nil {
		return plain(withPort.Addr()), true
	}
	if inner, ok := strings.CutPrefix(entry, "["); ok {
		entry = strings.TrimSuffix(inner, "]")
	}
	addr, err := netip.ParseAddr(entry)
	return plain(addr), err == nil
}

// plain is addr in the form networks are compared with: an IPv4 address as
// itself when it was mapped into IPv6, and without a zone.
func plain(addr netip.Addr) netip.Addr { return addr.Unmap().WithZone("") }
