package peers

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Legacy is the agreement of a peer whose feeds run without TLS and without
// a login. It takes the place of Inbound and Outbound; a peer has one kind
// or the other. No field of it can hold a username, a password or a TLS
// setting, so what works from it alone cannot send a password.
type Legacy struct {
	// From is where the peer connects from. Without entries, it may not
	// feed this site.
	From []LegacySource `yaml:"from,omitempty"`
	// Outbound is set when this site feeds the peer.
	Outbound *LegacyOutbound `yaml:"outbound,omitempty"`
}

// LegacyOutbound says where and how to feed a legacy peer.
type LegacyOutbound struct {
	// Host is a host name or an address, an IPv6 one without brackets.
	Host string `yaml:"host"`
	// Port is 0 when the agreement names none; see Address.
	Port        int           `yaml:"port,omitempty"`
	QueueWindow time.Duration `yaml:"queue-window,omitempty"`
	Connections Connections   `yaml:"connections,omitempty"`
}

const (
	// DefaultLegacyPort is the port of an outbound legacy agreement that
	// names none.
	DefaultLegacyPort = 119
	// The widest networks a legacy peer may connect from.
	minLegacyBits4 = 24
	minLegacyBits6 = 64
)

// Address returns the host and port to connect to, as an operator reads them.
func (o LegacyOutbound) Address() string { return o.address(o.Host) }

// DialAddress is Address with the host as LookupName gives it.
func (o LegacyOutbound) DialAddress() string { return o.address(LookupName(o.Host)) }

func (o LegacyOutbound) address(host string) string {
	port := o.Port
	if port == 0 {
		port = DefaultLegacyPort
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// LookupName returns the host of a legacy peer as the resolver must get it.
// With a dot at the end, the resolver does not try the name below its search
// domains, where a wildcard could make another host the peer, with no
// certificate to tell. A name of one part is meant to be found there, and an
// address stays as it is.
func LookupName(host string) string {
	if _, err := netip.ParseAddr(host); err == nil || !strings.Contains(host, ".") || strings.HasSuffix(host, ".") {
		return host
	}
	return host + "."
}

var broadcast = netip.AddrFrom4([4]byte{255, 255, 255, 255})

// UnusableLegacyAddress says why no legacy peer can connect from the address,
// or returns "" if one can. Private addresses are fine, as peers in one network
// have them.
func UnusableLegacyAddress(addr netip.Addr) string {
	addr = addr.Unmap()
	switch {
	case addr.IsLoopback():
		return "a loopback address"
	case addr.IsUnspecified():
		return "the unspecified address"
	case addr.IsMulticast():
		return "a multicast address"
	case addr.IsLinkLocalUnicast():
		return "a link-local address"
	case addr == broadcast:
		return "the broadcast address"
	}
	return ""
}

// QueueRetention and ConnectionLimit are as for an Outbound.
func (o LegacyOutbound) QueueRetention() time.Duration { return queueRetention(o.QueueWindow) }
func (o LegacyOutbound) ConnectionLimit() int          { return connectionLimit(o.Connections) }

// ParseLegacyAddress reads the host of an outbound legacy feed, with or
// without a port: news.example.com, news.example.com:1119, 192.0.2.1,
// 2001:db8::1 or [2001:db8::1]:119. The port is 0 when there is none.
func ParseLegacyAddress(text string) (host string, port int, err error) {
	if inner, found := strings.CutPrefix(text, "["); found && strings.HasSuffix(inner, "]") {
		return strings.TrimSuffix(inner, "]"), 0, nil
	}
	if _, err := netip.ParseAddr(text); err == nil || !strings.Contains(text, ":") {
		return text, 0, nil
	}
	host, digits, err := net.SplitHostPort(text)
	if err != nil {
		return "", 0, errLegacyHost
	}
	port, err = strconv.Atoi(digits)
	if err != nil || port < 1 || port > 65535 {
		return "", 0, errLegacyPort
	}
	return host, port, nil
}

var (
	errLegacyHost = errors.New("the host of an outbound legacy feed must be a host name or an address")
	errLegacyZone = errors.New("the zone of an IPv6 address must be the name of a network interface")
	errLegacyPort = errors.New("the port of an outbound legacy feed must be in the range 1–65535")
)

// LegacySource is one entry of where a legacy peer connects from: a host
// name or a network, which for a single address has all its bits. The zero
// value is neither, and a Registry refuses it.
type LegacySource struct {
	name    string
	network netip.Prefix
}

// LegacySourceError says why an entry cannot be a LegacySource.
type LegacySourceError struct{ Entry, Reason string }

func (e *LegacySourceError) Error() string {
	return fmt.Sprintf("legacy source %q %s", e.Entry, e.Reason)
}

// ParseLegacySource reads a host name, an address or a network. An IPv4
// address in IPv6 form is the IPv4 address, and names become lowercase, so
// that equal sources compare equal.
func ParseLegacySource(text string) (LegacySource, error) {
	refuse := func(reason string) (LegacySource, error) {
		return LegacySource{}, &LegacySourceError{Entry: text, Reason: reason}
	}
	network, isNetwork := parseNetwork(text)
	if !isNetwork {
		name := strings.ToLower(strings.TrimSuffix(text, "."))
		if !validHostName(name) {
			return refuse("is not a host name, an address or a network")
		}
		if name == "localhost" || strings.HasSuffix(name, ".localhost") {
			return refuse("is this host itself")
		}
		return LegacySource{name: name}, nil
	}
	addr := network.Addr()
	switch {
	case addr.Is4() && network.Bits() < minLegacyBits4, addr.Is6() && network.Bits() < minLegacyBits6:
		return refuse(fmt.Sprintf("is too wide: a network may be at most a /%d for IPv4 and a /%d for IPv6", minLegacyBits4, minLegacyBits6))
	case network != network.Masked():
		return refuse(fmt.Sprintf("is not the start of its network: use %s, or the address alone", network.Masked()))
	case network.Contains(broadcast):
		addr = broadcast
	}
	// All other ranges that no peer can have are wider than a network may be,
	// or begin with the network, so its first address stands for the rest.
	if reason := UnusableLegacyAddress(addr); reason != "" {
		return refuse("has " + reason)
	}
	return LegacySource{network: network}, nil
}

// parseNetwork reads an address or a network, with IPv4 in IPv6 form turned
// into IPv4. It takes no zone, which means something on one host only.
func parseNetwork(text string) (netip.Prefix, bool) {
	addrText, bitsText, hasBits := strings.Cut(text, "/")
	addr, err := netip.ParseAddr(addrText)
	if err != nil || addr.Zone() != "" {
		return netip.Prefix{}, false
	}
	bits := addr.BitLen()
	if hasBits {
		value, err := strconv.ParseUint(bitsText, 10, 8)
		if err != nil || int(value) > bits {
			return netip.Prefix{}, false
		}
		bits = int(value)
	}
	if addr.Is4In6() && bits >= 96 {
		addr, bits = addr.Unmap(), bits-96
	}
	return netip.PrefixFrom(addr, bits), true
}

// Name returns the host name to look up, or "" when the source is a network.
func (s LegacySource) Name() string { return s.name }

// Network returns the network, or the zero Prefix when the source is a name.
func (s LegacySource) Network() netip.Prefix { return s.network }

// overlaps reports whether the entries themselves share an address or a
// name. What a name stands for is not looked up here.
func (s LegacySource) overlaps(other LegacySource) bool {
	if s.name != "" || other.name != "" {
		return s.name == other.name
	}
	return s.network.Overlaps(other.network)
}

func (s LegacySource) String() string {
	switch {
	case s.name != "":
		return s.name
	case s.network.IsSingleIP():
		return s.network.Addr().String()
	case s.network.IsValid():
		return s.network.String()
	}
	return ""
}

func (s LegacySource) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

func (s *LegacySource) UnmarshalText(text []byte) error {
	source, err := ParseLegacySource(string(text))
	if err != nil {
		return err
	}
	*s = source
	return nil
}

// validHostName reports whether name can be a host name. One that ends in a
// number is a mistyped address, which some resolvers take for one.
func validHostName(name string) bool {
	if len(name) > 253 {
		return false
	}
	last := ""
	for label := range strings.SplitSeq(name, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, ch := range strings.ToLower(label) {
			if !alphanumeric(ch) && ch != '-' && ch != '_' {
				return false
			}
		}
		last = label
	}
	return strings.Trim(last, "0123456789") != ""
}

// validZone reports whether the zone of an address, if it has one, looks like
// the name or number of a network interface. netip takes any text there, and
// the address is shown on terminals.
func validZone(zone string) bool {
	return !strings.ContainsFunc(zone, func(ch rune) bool {
		return !(ch >= 'A' && ch <= 'Z') && !alphanumeric(ch) && !strings.ContainsRune(".-_", ch)
	})
}

func (l *Legacy) clone() *Legacy {
	if l == nil {
		return nil
	}
	next := Legacy{From: slices.Clone(l.From)}
	if l.Outbound != nil {
		outbound := *l.Outbound
		next.Outbound = &outbound
	}
	return &next
}

func validateLegacy(p Peer) error {
	if p.Legacy == nil {
		return nil
	}
	if p.Inbound != nil || p.Outbound != nil {
		return errors.New("a peer with an NNTP login cannot be legacy: remove its inbound and outbound agreements, or its legacy one")
	}
	if len(p.Legacy.From) == 0 && p.Legacy.Outbound == nil {
		return errors.New("a legacy agreement must say where the peer connects from, or where to feed it")
	}
	if slices.Contains(p.Legacy.From, LegacySource{}) {
		return errors.New("a legacy source is empty")
	}
	out := p.Legacy.Outbound
	if out == nil {
		return nil
	}
	if addr, err := netip.ParseAddr(out.Host); err == nil {
		if !validZone(addr.Zone()) {
			return errLegacyZone
		}
	} else if !validHostName(strings.TrimSuffix(out.Host, ".")) {
		return errLegacyHost
	}
	if out.Port < 0 || out.Port > 65535 {
		return errLegacyPort
	}
	return validateQueue(out.QueueWindow, out.Connections)
}
