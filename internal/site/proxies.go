package site

import (
	"fmt"
	"net/netip"
	"strings"
)

// ParseProxies reads web.trusted-proxies: addresses and networks, separated
// by commas.
func ParseProxies(text string) ([]netip.Prefix, error) {
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	var proxies []netip.Prefix
	for item := range strings.SplitSeq(text, ",") {
		item = strings.TrimSpace(item)
		network, err := netip.ParsePrefix(item)
		if err != nil {
			addr, addrErr := netip.ParseAddr(item)
			if addrErr != nil || addr.Zone() != "" {
				return nil, fmt.Errorf("%q is not an address or a network", item)
			}
			addr = addr.Unmap()
			network = netip.PrefixFrom(addr, addr.BitLen())
		}
		// Addresses are compared with IPv4 ones in their own form.
		if network.Addr().Is4In6() {
			return nil, fmt.Errorf("write the IPv4 network %q in its IPv4 form", item)
		}
		if network.Bits() == 0 {
			return nil, fmt.Errorf("%q would trust every client", item)
		}
		proxies = append(proxies, network.Masked())
	}
	return proxies, nil
}

func checkProxies(name, text string) error {
	if _, err := ParseProxies(text); err != nil {
		return fmt.Errorf("%s must be addresses and networks such as 10.0.0.1,fd00::/8, or empty for none, not %q: %w", name, text, err)
	}
	return nil
}
