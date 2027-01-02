// Package legacyaddr says which legacy peer an address belongs to. A legacy
// peer has no login: where it connects from is all that tells who it is
// (peers.Legacy). So in doubt, an address belongs to nobody.
//
// The answer comes from memory. A Book keeps the addresses of the host names
// that the peers are given by, and looks them up in the background. It never
// asks the DNS for the name of an address.
//
// The Book's lock is taken under the daemon's mutex, and no other lock is
// taken under it. Peer takes no lock.
package legacyaddr

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/isotopp/gonn/internal/peers"
)

const (
	// refreshInterval is how often every name is looked up again.
	refreshInterval = 15 * time.Minute
	// holdTime is how long an answer holds after the last lookup that
	// succeeded.
	holdTime = 24 * time.Hour
	// lookupTimeout is the time for one name. A resolver gives each of its
	// servers 5 seconds, so this reaches the second one if the first is down.
	lookupTimeout = 15 * time.Second
	// maxLookups is how many names are looked up at a time.
	maxLookups = 8
	// maxAddresses is how many addresses an answer may have. No news host has
	// more, and each could feed as the peer.
	maxAddresses = 32
)

// Resolver looks up the addresses of a name for the network "ip4" or "ip6".
// *net.Resolver is one.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// Book knows the addresses of the legacy peers of the active registry.
type Book struct {
	resolver Resolver
	ctx      context.Context
	cancel   context.CancelFunc
	// tasks are the lookups and the goroutine that watches the clock.
	tasks sync.WaitGroup
	// table is what Peer reads. It is replaced, never changed.
	table atomic.Pointer[table]

	mu      sync.Mutex
	stopped bool
	peers   []peerSources
	hosts   map[string]*host
	// running is the number of lookups under way, also those for names that
	// are no longer in hosts.
	running int
	// expiry fires when the oldest answer has held for holdTime.
	expiry *time.Timer
	// shared has the addresses that several peers have, as last logged.
	shared map[netip.Addr]sharing
}

// sharing says which peers have an address, and which of them keeps it because
// it is set for it as an address or network. Between names nobody does.
type sharing struct{ peers, keeper string }

// peerSources is where one legacy peer connects from.
type peerSources struct {
	peer string
	from []peers.LegacySource
}

// host is a name and what the DNS said about it.
type host struct {
	name, peer string
	// due asks for a lookup, running says that one is under way. Both are
	// set when the lookup under way may be too old.
	due, running bool
	// answers are the last good ones, for each of families.
	answers [len(families)]answer
	// logged are the addresses, ignored the useless ones, and failure the
	// worst failure since the last success, as last logged.
	logged  []netip.Addr
	ignored []netip.Addr
	failure failure
}

// families are the networks that a name is looked up for. Each is a question
// of its own, as net.Resolver keeps quiet about a failure of one of them when
// it is asked for both.
var families = [...]string{"ip4", "ip6"}

type answer struct {
	addresses []netip.Addr
	at        time.Time
}

type failure int

const (
	noFailure failure = iota
	// partFailed means that only one family has an answer.
	partFailed
	allFailed
)

// table has the addresses of the peers.
type table struct {
	// named are the addresses that names stand for and no network has. One
	// that peers share has "".
	named    map[netip.Addr]string
	networks []network
}

type network struct {
	prefix netip.Prefix
	peer   string
}

// Start returns the Book of the registry and begins to look up its names,
// without waiting for an answer. Until it has one, a name has no address. The
// caller must call Stop.
func Start(ctx context.Context, registry peers.Registry, resolver Resolver) *Book {
	ctx, cancel := context.WithCancel(ctx)
	b := &Book{resolver: resolver, ctx: ctx, cancel: cancel, expiry: time.NewTimer(holdTime)}
	b.Publish(registry)
	b.tasks.Go(b.watch)
	return b
}

// Stop ends the lookups and waits for them. Publish and Refresh look up
// nothing any more after it.
func (b *Book) Stop() {
	b.mu.Lock()
	b.stopped = true
	b.mu.Unlock()
	b.cancel()
	b.tasks.Wait()
	b.expiry.Stop()
}

// Peer returns the legacy peer that the address belongs to. It never waits.
func (b *Book) Peer(address netip.Addr) (peer string, found bool) {
	address = plain(address)
	known := b.table.Load()
	if peer, found := known.named[address]; found {
		return peer, peer != ""
	}
	for _, network := range known.networks {
		if network.prefix.Contains(address) {
			return network.peer, true
		}
	}
	return "", false
}

// Publish makes the registry the active one. What it no longer names has no
// address when Publish returns. Names that are new are looked up at once.
func (b *Book) Publish(registry peers.Registry) {
	b.mu.Lock()
	defer b.mu.Unlock()
	hosts := make(map[string]*host)
	b.peers = nil
	for _, peer := range registry.Entries() {
		if !peer.HasLegacyInbound() {
			continue
		}
		b.peers = append(b.peers, peerSources{peer: peer.Name, from: peer.Legacy.From})
		for _, source := range peer.Legacy.From {
			name := source.Name()
			if name == "" {
				continue
			}
			known := b.hosts[name]
			if known == nil {
				known = cmp.Or(hosts[name], &host{name: name, due: true})
			}
			known.peer = peer.Name
			hosts[name] = known
		}
	}
	b.hosts = hosts
	b.rebuild()
	b.startLookups()
}

// Refresh looks up every name again. It does not wait for the answers.
func (b *Book) Refresh() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, host := range b.hosts {
		host.due = true
	}
	b.startLookups()
}

// watch looks up all names at each interval, and drops answers when they have
// held for too long.
func (b *Book) watch() {
	refresh := time.NewTicker(refreshInterval)
	defer refresh.Stop()
	for {
		select {
		case <-b.ctx.Done():
			return
		case <-refresh.C:
			b.Refresh()
		case <-b.expiry.C:
			b.mu.Lock()
			b.rebuild()
			b.mu.Unlock()
		}
	}
}

// startLookups requires the lock. It starts lookups for the names that are
// due, as many as may run.
func (b *Book) startLookups() {
	if b.stopped || b.ctx.Err() != nil {
		return
	}
	for _, host := range b.hosts {
		if b.running >= maxLookups {
			return // The end of a lookup starts the next.
		}
		if host.due && !host.running {
			host.due, host.running = false, true
			b.running++
			b.tasks.Go(func() { b.lookUp(host) })
		}
	}
}

// result is the answer of the resolver for one family.
type result struct {
	addresses, ignored []netip.Addr
	err                error
}

// lookUp asks for both families of a name and enters the answer.
func (b *Book) lookUp(host *host) {
	ctx, cancel := context.WithTimeout(b.ctx, lookupTimeout)
	defer cancel()
	var results [len(families)]result
	var asked sync.WaitGroup
	for i, family := range families {
		asked.Go(func() { results[i] = b.ask(ctx, family, host.name) })
	}
	asked.Wait()

	b.mu.Lock()
	defer b.mu.Unlock()
	b.running--
	host.running = false
	// A lookup that was cut off says nothing, and neither does one for a name
	// that is gone, or that was gone and is back as another host.
	if b.ctx.Err() == nil && b.hosts[host.name] == host {
		host.enter(results, time.Now())
		b.rebuild()
	}
	b.startLookups()
}

func (b *Book) ask(ctx context.Context, family, name string) result {
	addresses, err := b.resolver.LookupNetIP(ctx, family, peers.LookupName(name))
	if err != nil {
		return result{err: err}
	}
	if len(addresses) > maxAddresses {
		return result{err: fmt.Errorf("the answer has %d addresses, more than %d", len(addresses), maxAddresses)}
	}
	var r result
	for _, address := range addresses {
		address = plain(address)
		if peers.UnusableLegacyAddress(address) == "" {
			r.addresses = append(r.addresses, address)
		} else {
			r.ignored = append(r.ignored, address)
		}
	}
	r.addresses, r.ignored = sorted(r.addresses), sorted(r.ignored)
	return r
}

var errNoAddress = errors.New("the answer has no address that a peer can have")

// enter takes in the results of a lookup and logs what is wrong with them. A
// name without any address has failed, and keeps its last answers. If it has
// one, a family without addresses is no failure: many hosts have only IPv4.
func (h *host) enter(results [len(families)]result, now time.Time) {
	var ignored []netip.Addr
	found := false
	for _, r := range results {
		found = found || len(r.addresses) > 0
		ignored = append(ignored, r.ignored...)
	}
	if len(ignored) > 0 && !slices.Equal(ignored, h.ignored) {
		slog.Warn("ignored addresses that a legacy peer cannot have", "peer", h.peer, "host", h.name, "addresses", texts(ignored))
	}
	h.ignored = ignored

	var failed failure
	var reason error
	for i, r := range results {
		switch {
		case len(r.addresses) > 0:
			h.answers[i] = answer{addresses: r.addresses, at: now}
		case found && (r.err == nil || saysNoAddress(r.err)):
			h.answers[i] = answer{}
		default:
			// Of two reasons, one other than a missing name says more.
			if err := cmp.Or(r.err, errNoAddress); reason == nil || saysNoAddress(reason) {
				reason = err
			}
			failed = partFailed
		}
	}
	if !found {
		failed = allFailed
	}
	switch {
	case failed == noFailure && h.failure != noFailure:
		slog.Info("lookup of a legacy peer's host works again", "peer", h.peer, "host", h.name)
		h.failure = noFailure
	case failed > h.failure:
		slog.Warn("lookup of a legacy peer's host failed, its last addresses hold for a day",
			"peer", h.peer, "host", h.name, "addresses", texts(h.addresses(now)), "error", reason)
		h.failure = failed
	}
}

// saysNoAddress reports whether the resolver's error is an answer: the name
// does not exist, or has no address of the family.
func saysNoAddress(err error) bool {
	if dnsError, ok := errors.AsType[*net.DNSError](err); ok {
		return dnsError.IsNotFound
	}
	// A name from the hosts file that has only addresses of the other family.
	_, ok := errors.AsType[*net.AddrError](err)
	return ok
}

// addresses returns the addresses that the name has now.
func (h *host) addresses(now time.Time) []netip.Addr {
	var all []netip.Addr
	for _, answer := range h.answers {
		if len(answer.addresses) > 0 && now.Before(answer.at.Add(holdTime)) {
			all = append(all, answer.addresses...)
		}
	}
	return sorted(all)
}

// rebuild requires the lock. It makes the table from the peers and the
// answers, logs what has changed, and sets the time when the next answer ends.
func (b *Book) rebuild() {
	now := time.Now()
	next := &table{named: make(map[netip.Addr]string)}
	owners := make(map[netip.Addr][]string)
	own := func(address netip.Addr, peer string) {
		if !slices.Contains(owners[address], peer) {
			owners[address] = append(owners[address], peer)
		}
	}
	for _, entry := range b.peers {
		for _, source := range entry.from {
			host := b.hosts[source.Name()]
			if host == nil {
				next.networks = append(next.networks, network{prefix: source.Network(), peer: entry.peer})
				continue
			}
			addresses := host.addresses(now)
			host.logChange(addresses)
			for _, address := range addresses {
				own(address, entry.peer)
			}
		}
	}
	shared := make(map[netip.Addr]sharing)
	for address := range owners {
		// Networks of two peers never overlap, so at most one keeps it. What
		// the operator has set wins over what the DNS says.
		keeper := ""
		for _, network := range next.networks {
			if network.prefix.Contains(address) {
				keeper = network.peer
				own(address, keeper)
			}
		}
		names := owners[address]
		if len(names) > 1 {
			slices.Sort(names)
			shared[address] = sharing{peers: strings.Join(names, ","), keeper: keeper}
		}
		switch {
		case keeper != "": // Peer finds the network.
		case len(names) > 1:
			next.named[address] = ""
		default:
			next.named[address] = names[0]
		}
	}
	b.table.Store(next)
	b.logShared(shared)
	b.expiry.Reset(b.untilExpiry(now))
}

// untilExpiry requires the lock.
func (b *Book) untilExpiry(now time.Time) time.Duration {
	wait := holdTime
	for _, host := range b.hosts {
		for _, answer := range host.answers {
			if left := answer.at.Add(holdTime).Sub(now); len(answer.addresses) > 0 && left > 0 {
				wait = min(wait, left)
			}
		}
	}
	return wait
}

func (h *host) logChange(addresses []netip.Addr) {
	if slices.Equal(addresses, h.logged) {
		return
	}
	h.logged = addresses
	if len(addresses) == 0 {
		slog.Warn("a legacy peer's host has no address any more", "peer", h.peer, "host", h.name)
		return
	}
	slog.Info("a legacy peer's host has new addresses", "peer", h.peer, "host", h.name, "addresses", texts(addresses))
}

// logShared requires the lock.
func (b *Book) logShared(shared map[netip.Addr]sharing) {
	for _, address := range slices.SortedFunc(maps.Keys(shared), netip.Addr.Compare) {
		now := shared[address]
		switch {
		case now == b.shared[address]:
		case now.keeper == "":
			slog.Warn("legacy peers share an address, it lets none of them in", "address", address.String(), "peers", now.peers)
		default:
			slog.Warn("legacy peers share an address, it lets in only the one it is set for", "address", address.String(), "peers", now.peers, "peer", now.keeper)
		}
	}
	for _, address := range slices.SortedFunc(maps.Keys(b.shared), netip.Addr.Compare) {
		if _, still := shared[address]; !still {
			slog.Info("legacy peers no longer share an address", "address", address.String(), "peers", b.shared[address].peers)
		}
	}
	b.shared = shared
}

// plain returns the address without a zone, and an IPv4 address in IPv6 form
// as the IPv4 address.
func plain(address netip.Addr) netip.Addr { return address.WithZone("").Unmap() }

func sorted(addresses []netip.Addr) []netip.Addr {
	slices.SortFunc(addresses, netip.Addr.Compare)
	return slices.Compact(addresses)
}

func texts(addresses []netip.Addr) string {
	all := make([]string, len(addresses))
	for i, address := range addresses {
		all[i] = address.String()
	}
	return strings.Join(all, ",")
}
