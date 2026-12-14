package nntp_test

import (
	"net/netip"
	"testing"

	"gonn/internal/nntp"
)

func TestAddressGroupKeepsIPv4WholeAndGroupsIPv6By64(t *testing.T) {
	for _, c := range []struct{ addr, want string }{
		{"192.0.2.7", "192.0.2.7/32"},
		{"::ffff:192.0.2.7", "192.0.2.7/32"},
		{"2001:db8:1:2:3:4:5:6", "2001:db8:1:2::/64"},
		{"2001:db8:1:2:ffff::1", "2001:db8:1:2::/64"},
		{"2001:db8:1:3::1", "2001:db8:1:3::/64"},
		{"fe80::1%en0", "fe80::/64"},
	} {
		if got := nntp.AddressGroup(netip.MustParseAddr(c.addr)); got.String() != c.want {
			t.Errorf("AddressGroup(%s) = %s; want %s", c.addr, got, c.want)
		}
	}
}
