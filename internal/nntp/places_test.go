package nntp

import (
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"testing"
)

// Whatever the sessions do, the counts are those of the open ones and within the
// shares, and nothing is left when all have gone.
func TestPlacesStayWithinTheirShares(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	for _, limit := range []int{1, 2, 3, 4, 16, 64} {
		s := newSessionPlaces(limit, 3)
		var open []*place
		ended := map[*place]bool{}
		for step := range 5000 {
			if len(open) > 0 && random.IntN(3) == 0 {
				p := open[random.IntN(len(open))]
				name := fmt.Sprint(random.IntN(4))
				var refusal *nntpReply
				switch {
				case p.waits && p.peer == "" && random.IntN(3) == 0:
					refusal = p.logInPeer("peer" + name)
				case p.waits && p.peer == "" && random.IntN(2) == 0:
					refusal = p.logInReader(name, 5)
				case p.peer != "" && p.reader == "":
					_, refusal = p.leaveLegacy()
				default:
					refusal = &refusedSessions // It just ends.
				}
				if refusal != nil {
					p.leave()
					p.leave()
					ended[p] = true
				}
			} else {
				addr := netip.AddrFrom4([4]byte{10, 0, byte(random.IntN(4)), byte(random.IntN(6))})
				peer, waits := "", true
				if random.IntN(4) == 0 {
					peer, waits = fmt.Sprint("peer", random.IntN(4)), random.IntN(2) == 0
				}
				var p *place
				p, _, _ = s.admit(net.TCPAddrFromAddrPort(netip.AddrPortFrom(addr, 1)), peer, waits, func() {})
				if p != nil {
					open = append(open, p)
				}
			}
			kept := open[:0]
			waiting, reading, peers := 0, 0, map[string]int{}
			for _, p := range open {
				if ended[p] || p.left {
					continue
				}
				kept = append(kept, p)
				if p.waits {
					waiting++
				}
				if p.reader != "" {
					reading++
				}
				if p.peer != "" {
					peers[p.peer]++
				}
			}
			open = kept
			if s.open != len(open) || s.open > limit || len(s.waiting) != waiting || waiting > max(1, limit/2) ||
				s.reading != reading || reading > max(1, limit*3/4) || len(s.peers) != len(peers) {
				t.Fatalf("limit %d, step %d: %d open of %d, %d waiting of %d, %d reading of %d", limit, step, s.open, len(open), len(s.waiting), waiting, s.reading, reading)
			}
			for name, count := range peers {
				if s.peers[name] != count || count > max(1, limit/4) {
					t.Fatalf("limit %d, step %d: %d sessions of %s, counted as %d", limit, step, count, name, s.peers[name])
				}
			}
		}
		for _, p := range open {
			p.leave()
		}
		if s.open != 0 || len(s.waiting)+len(s.byAddress)+len(s.byNetwork)+len(s.peers)+len(s.readers)+s.reading != 0 {
			t.Errorf("limit %d: left over: %+v", limit, s)
		}
	}
}

// A session whose place went to another while its password was checked cannot take
// one after all.
func TestADisplacedSessionCannotLogIn(t *testing.T) {
	s := newSessionPlaces(2, 1)
	from := func(address string) net.Addr {
		return net.TCPAddrFromAddrPort(netip.AddrPortFrom(netip.MustParseAddr(address), 1))
	}
	ended := false
	first, _, _ := s.admit(from("192.0.2.1"), "", true, func() { ended = true })
	second, displaced, refusal := s.admit(from("198.51.100.1"), "", true, func() {})
	if refusal != nil || displaced != first || !ended {
		t.Fatalf("displaced %v, ended %v, refused %v", displaced, ended, refusal)
	}
	if first.logInPeer("a") == nil || first.logInReader("a", 16) == nil {
		t.Error("the displaced session logs in")
	}
	if _, refusal := first.leaveLegacy(); refusal == nil {
		t.Error("the displaced session waits for a login again")
	}
	first.leave()
	if s.open != 1 || second.logInPeer("a") != nil {
		t.Errorf("%d open; the other session cannot log in", s.open)
	}
}

// A network with many sessions gives way, not one that has waited longer with few.
func TestTheNetworkWithTheMostSessionsGivesWay(t *testing.T) {
	s := newSessionPlaces(8, 4) // Four may wait.
	admit := func(address string) (p, displaced *place) {
		t.Helper()
		p, displaced, refusal := s.admit(net.TCPAddrFromAddrPort(netip.AddrPortFrom(netip.MustParseAddr(address), 1)), "", true, func() {})
		if refusal != nil {
			t.Fatalf("%s is refused: %v", address, refusal)
		}
		return p, displaced
	}
	patient, _ := admit("192.0.2.1")
	first, _ := admit("198.51.100.1")
	admit("198.51.100.2")
	admit("198.51.100.3")
	if _, displaced := admit("203.0.113.1"); displaced != first || patient.left {
		t.Errorf("%+v had to go; want the first of the network with three", displaced)
	}
}
