package legacyaddr

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/peers"
)

// The tests run in a synctest bubble, so its clock stands in for the real one.

var (
	errMissing = &net.DNSError{Err: "no such host", IsNotFound: true}
	errServer  = &net.DNSError{Err: "server misbehaving", IsTemporary: true}
)

// fakeDNS answers for names without the dot at their end. A name it does not
// have is missing.
type fakeDNS struct {
	mu      sync.Mutex
	answers map[string][]string // addresses by name
	errors  map[string]error    // by name, or by name and family: "a.example ip6"
	delay   time.Duration
	asked   map[string]int // lookups by name, counted for ip4
	exact   []string       // the names as they were asked
	names   int            // questions for ip4 under way
	most    int            // the most of them at a time
}

func (d *fakeDNS) LookupNetIP(ctx context.Context, family, asked string) ([]netip.Addr, error) {
	name := strings.TrimSuffix(asked, ".")
	d.mu.Lock()
	delay := d.delay
	if family == "ip4" {
		d.asked[name]++
		d.exact = append(d.exact, asked)
		d.names++
		d.most = max(d.most, d.names)
		defer func() { d.mu.Lock(); d.names--; d.mu.Unlock() }()
	}
	d.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, key := range []string{name, name + " " + family} {
		if err := d.errors[key]; err != nil {
			return nil, err
		}
	}
	var found []netip.Addr
	for _, text := range d.answers[name] {
		address := netip.MustParseAddr(text)
		if address.Is4() == (family == "ip4") {
			found = append(found, address)
		}
	}
	if len(found) == 0 {
		return nil, errMissing
	}
	return found, nil
}

func (d *fakeDNS) set(name string, addresses ...string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.answers[name] = addresses
}

func (d *fakeDNS) fail(name string, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.errors[name] = err
}

func (d *fakeDNS) slow(delay time.Duration) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.delay = delay
}

func (d *fakeDNS) count(name string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.asked[name]
}

type fixture struct {
	*testing.T
	dns  *fakeDNS
	book *Book
	log  *logText
}

// logText is a log that a test reads while the Book may write.
type logText struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (l *logText) Write(line []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(line)
}

func (l *logText) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

// run starts a Book with the peers, each "name source source...", and runs
// the test in a bubble once the first lookups have ended or wait.
func run(t *testing.T, prepare func(*fakeDNS), entries []string, test func(*fixture)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		f := &fixture{T: t, log: new(logText), dns: &fakeDNS{
			answers: make(map[string][]string), errors: make(map[string]error), asked: make(map[string]int),
		}}
		previous := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(f.log, nil)))
		defer slog.SetDefault(previous)
		if prepare != nil {
			prepare(f.dns)
		}
		f.book = Start(t.Context(), registry(t, entries...), f.dns)
		defer f.book.Stop()
		synctest.Wait()
		test(f)
	})
}

func registry(t *testing.T, entries ...string) peers.Registry {
	t.Helper()
	var list []peers.Peer
	for _, entry := range entries {
		fields := strings.Fields(entry)
		legacy := &peers.Legacy{}
		for _, text := range fields[1:] {
			source, err := peers.ParseLegacySource(text)
			if err != nil {
				t.Fatal(err)
			}
			legacy.From = append(legacy.From, source)
		}
		list = append(list, peers.Peer{Name: fields[0], Legacy: legacy})
	}
	made, err := peers.NewRegistry(list)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// owner checks who has the address, "" for nobody.
func (f *fixture) owner(address, want string) {
	f.Helper()
	got, found := f.book.Peer(netip.MustParseAddr(address))
	if got != want || found != (want != "") {
		f.Errorf("%s belongs to %q (%v), want %q", address, got, found, want)
	}
}

// logged checks how many lines have all the texts.
func (f *fixture) logged(want int, texts ...string) {
	f.Helper()
	got := 0
	for line := range strings.Lines(f.log.String()) {
		all := true
		for _, text := range texts {
			all = all && strings.Contains(line, text)
		}
		if all {
			got++
		}
	}
	if got != want {
		f.Errorf("%d log lines have %q, want %d:\n%s", got, texts, want, f.log)
	}
}

func (f *fixture) pass(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func TestNetworksAndAddresses(t *testing.T) {
	run(t, nil, []string{"four 192.0.2.0/28 192.0.2.4 ::ffff:198.51.100.7", "six 2001:db8::/64 2001:db8:1::5"}, func(f *fixture) {
		f.owner("192.0.2.15", "four")
		f.owner("192.0.2.4", "four")
		f.owner("192.0.2.16", "")
		f.owner("::ffff:192.0.2.1", "four")
		f.owner("::ffff:192.0.2.1%eth0", "four")
		f.owner("198.51.100.7", "four")
		f.owner("2001:db8::99", "six")
		f.owner("2001:db8::99%eth0", "six")
		f.owner("2001:db8:1::5", "six")
		f.owner("2001:db8:1::6", "")
		if _, found := f.book.Peer(netip.Addr{}); found {
			f.Error("no address belongs to a peer")
		}
	})
}

func TestNamesHaveAllTheirAddresses(t *testing.T) {
	run(t, func(d *fakeDNS) {
		d.set("a.example", "192.0.2.1", "192.0.2.2", "2001:db8::1", "::ffff:192.0.2.3")
		d.set("inn", "192.0.2.9")
	}, []string{"a a.example inn"}, func(f *fixture) {
		for _, address := range []string{"192.0.2.1", "192.0.2.2", "192.0.2.3", "192.0.2.9", "2001:db8::1", "::ffff:192.0.2.1"} {
			f.owner(address, "a")
		}
		// The search domains count only for a name of one part.
		if got := strings.Join(f.dns.exact, " "); !strings.Contains(got, "a.example.") || strings.Contains(got, "inn.") {
			f.Errorf("asked for %q", got)
		}
	})
}

// Neither the start, nor a question, nor a change waits for the DNS.
func TestNobodyWaitsForTheDNS(t *testing.T) {
	run(t, func(d *fakeDNS) { d.set("a.example", "192.0.2.1"); d.slow(10 * time.Second) }, []string{"a a.example"}, func(f *fixture) {
		start := time.Now()
		f.owner("192.0.2.1", "")
		f.book.Refresh()
		f.book.Publish(registry(f.T, "a a.example 192.0.2.7"))
		f.owner("192.0.2.7", "a")
		if waited := time.Since(start); waited != 0 {
			f.Errorf("waited for %s", waited)
		}
		f.pass(10 * time.Second)
		f.owner("192.0.2.1", "a")
	})
}

func TestLookupHasATimeLimit(t *testing.T) {
	run(t, func(d *fakeDNS) { d.set("a.example", "192.0.2.1"); d.slow(time.Hour) }, []string{"a a.example"}, func(f *fixture) {
		f.pass(lookupTimeout)
		f.logged(1, "WARN", "failed", "host=a.example", "deadline exceeded")
		f.dns.slow(0)
		f.pass(refreshInterval)
		f.owner("192.0.2.1", "a")
		f.logged(1, "works again", "host=a.example")
	})
}

func TestLookupsAreBounded(t *testing.T) {
	const names = 3*maxLookups + 1
	entry := "a"
	for i := range names {
		entry += fmt.Sprintf(" n%d.example", i)
	}
	run(t, func(d *fakeDNS) {
		d.slow(time.Second)
		for i := range names {
			d.set(fmt.Sprintf("n%d.example", i), fmt.Sprintf("192.0.2.%d", i+1))
		}
	}, []string{entry}, func(f *fixture) {
		f.pass(4 * time.Second)
		for i := range names {
			f.owner(fmt.Sprintf("192.0.2.%d", i+1), "a")
		}
		if f.dns.most != maxLookups {
			f.Errorf("%d names at a time, want %d", f.dns.most, maxLookups)
		}
	})
}

func TestWhenNamesAreLookedUp(t *testing.T) {
	run(t, nil, []string{"a a.example"}, func(f *fixture) {
		counts := func(when string, a, b int) {
			f.Helper()
			if gotA, gotB := f.dns.count("a.example"), f.dns.count("b.example"); gotA != a || gotB != b {
				f.Errorf("%s: %d and %d lookups, want %d and %d", when, gotA, gotB, a, b)
			}
		}
		counts("start", 1, 0)
		f.book.Publish(registry(f.T, "a a.example", "b b.example"))
		synctest.Wait()
		counts("new name", 1, 1)
		f.book.Refresh()
		synctest.Wait()
		counts("reload", 2, 2)
		f.pass(refreshInterval - time.Second)
		counts("before the interval", 2, 2)
		f.pass(time.Second)
		counts("interval", 3, 3)
		f.book.Publish(registry(f.T, "a a.example"))
		f.pass(refreshInterval)
		counts("name removed", 4, 3)
	})
}

// The answer under way may be older than the reload, so the name is asked for
// once more.
func TestRefreshDuringALookup(t *testing.T) {
	run(t, func(d *fakeDNS) { d.set("a.example", "192.0.2.1"); d.slow(time.Second) }, []string{"a a.example"}, func(f *fixture) {
		f.book.Refresh()
		f.book.Refresh()
		f.pass(time.Minute)
		if got := f.dns.count("a.example"); got != 2 {
			f.Errorf("%d lookups, want 2", got)
		}
	})
}

func TestAddressChanges(t *testing.T) {
	run(t, func(d *fakeDNS) { d.set("a.example", "192.0.2.1", "192.0.2.2") }, []string{"a a.example"}, func(f *fixture) {
		f.dns.set("a.example", "192.0.2.2", "192.0.2.1") // The order is no change.
		f.pass(refreshInterval)
		f.logged(1, "new addresses")
		f.dns.set("a.example", "192.0.2.3")
		f.pass(refreshInterval)
		f.owner("192.0.2.1", "")
		f.owner("192.0.2.3", "a")
		f.pass(3 * refreshInterval)
		f.logged(2, "INFO", "new addresses", "peer=a", "host=a.example")
	})
}

func TestTheLastAnswerHoldsForADay(t *testing.T) {
	for _, failure := range []error{errMissing, errServer, errors.New("network is unreachable")} {
		t.Run(failure.Error(), func(t *testing.T) {
			run(t, func(d *fakeDNS) { d.set("a.example", "192.0.2.1", "2001:db8::1") }, []string{"a a.example"}, func(f *fixture) {
				f.pass(refreshInterval) // The day begins with the last success.
				f.dns.fail("a.example", failure)
				f.pass(holdTime - time.Second)
				f.owner("192.0.2.1", "a")
				f.owner("2001:db8::1", "a")
				f.logged(1, "WARN", "failed", "peer=a", "host=a.example", failure.Error())
				f.pass(time.Second)
				f.owner("192.0.2.1", "")
				f.owner("2001:db8::1", "")
				f.pass(holdTime)
				f.logged(1, "WARN", "no address any more")
				f.logged(1, "WARN", "failed")
				f.dns.fail("a.example", nil)
				f.pass(refreshInterval)
				f.owner("192.0.2.1", "a")
				f.logged(1, "works again")
			})
		})
	}
}

// One family can fail for itself: its addresses hold, those of the other
// follow the DNS.
func TestOneFamilyFails(t *testing.T) {
	run(t, func(d *fakeDNS) { d.set("a.example", "192.0.2.1", "2001:db8::1") }, []string{"a a.example"}, func(f *fixture) {
		f.dns.set("a.example", "192.0.2.2")
		f.dns.fail("a.example ip6", errServer)
		f.pass(refreshInterval)
		f.owner("192.0.2.1", "")
		f.owner("192.0.2.2", "a")
		f.owner("2001:db8::1", "a")
		f.pass(holdTime)
		f.owner("192.0.2.2", "a")
		f.owner("2001:db8::1", "")
		f.logged(1, "failed", "server misbehaving")
	})
}

// A host that gives up a family has no failure.
func TestOneFamilyIsGone(t *testing.T) {
	run(t, func(d *fakeDNS) { d.set("a.example", "192.0.2.1", "2001:db8::1") }, []string{"a a.example"}, func(f *fixture) {
		f.dns.set("a.example", "2001:db8::1")
		// This is what the resolver says for a name in the hosts file.
		f.dns.fail("a.example ip4", &net.AddrError{Err: "no suitable address found"})
		f.pass(refreshInterval)
		f.owner("192.0.2.1", "")
		f.owner("2001:db8::1", "a")
		f.logged(0, "failed")
	})
}

func TestAddressesThatNoPeerCanHave(t *testing.T) {
	useless := []string{"127.0.0.1", "127.8.8.8", "::1", "0.0.0.0", "::", "224.0.0.1", "ff02::1", "169.254.1.1", "fe80::1", "255.255.255.255", "::ffff:127.0.0.1"}
	run(t, func(d *fakeDNS) { d.set("a.example", append(useless, "10.0.0.1")...) }, []string{"a a.example"}, func(f *fixture) {
		for _, address := range useless {
			f.owner(address, "")
		}
		f.owner("10.0.0.1", "a")
		// With nothing else in it, the answer is a failure.
		f.dns.set("a.example", "127.0.0.1")
		f.pass(2 * refreshInterval)
		f.owner("10.0.0.1", "a")
		f.owner("127.0.0.1", "")
		f.logged(1, "failed", "no address that a peer can have")
		f.logged(2, "WARN", "ignored") // Once for each of the two answers.
	})
}

func TestSharedAddresses(t *testing.T) {
	run(t, func(d *fakeDNS) {
		d.set("a.example", "192.0.2.1", "192.0.2.2")
		d.set("b.example", "192.0.2.1", "192.0.2.3", "198.51.100.5")
		d.set("own.example", "198.51.100.6")
	}, []string{"a a.example", "b b.example", "net 198.51.100.0/24 198.51.100.6 own.example"}, func(f *fixture) {
		f.pass(3 * refreshInterval)
		f.owner("192.0.2.1", "") // of two names
		f.owner("192.0.2.2", "a")
		f.owner("192.0.2.3", "b")
		f.owner("198.51.100.5", "net") // of a name and a network
		f.owner("::ffff:198.51.100.5", "net")
		f.owner("198.51.100.6", "net") // of one peer only
		f.owner("198.51.100.7", "net")
		f.logged(1, "WARN", "share", "address=192.0.2.1", "peers=a,b")
		f.logged(1, "WARN", "share", "address=198.51.100.5", "peers=b,net", "peer=net")
		f.logged(2, "WARN", "share")

		f.dns.set("b.example", "192.0.2.3")
		f.pass(refreshInterval)
		f.owner("192.0.2.1", "a")
		f.owner("198.51.100.5", "net")
		f.logged(2, "INFO", "no longer share")
	})
}

// What the operator has set for a peer stays with it, whatever the names of
// others say, also when several names say it.
func TestNamesDoNotTakeAnAddressThatIsSet(t *testing.T) {
	run(t, func(d *fakeDNS) {
		d.set("a.example", "198.51.100.5")
		d.set("b.example", "198.51.100.5", "2001:db8::7")
	}, []string{"a a.example", "b b.example", "set 198.51.100.5 2001:db8::/64"}, func(f *fixture) {
		f.owner("198.51.100.5", "set")
		f.owner("2001:db8::7", "set")
		f.pass(2 * refreshInterval)
		f.logged(1, "WARN", "share", "address=198.51.100.5", "peers=a,b,set", "peer=set")
		f.logged(1, "WARN", "share", "address=2001:db8::7", "peers=b,set", "peer=set")
		// Without the entry, the names share the address.
		f.book.Publish(registry(f.T, "a a.example", "b b.example"))
		f.owner("198.51.100.5", "")
		f.owner("2001:db8::7", "b")
		f.logged(1, "WARN", "share", "none of them", "address=198.51.100.5")
	})
}

// An answer with too many addresses is a failure, and the log has their number.
func TestAnswerWithTooManyAddresses(t *testing.T) {
	many := make([]string, maxAddresses+1)
	for i := range many {
		many[i] = fmt.Sprintf("192.0.2.%d", i+1)
	}
	run(t, func(d *fakeDNS) { d.set("a.example", many[1:]...) }, []string{"a a.example"}, func(f *fixture) {
		f.owner("192.0.2.33", "a")
		f.dns.set("a.example", "198.51.100.1")
		f.pass(refreshInterval)
		f.dns.set("a.example", many...)
		f.pass(refreshInterval)
		f.owner("192.0.2.33", "")
		f.owner("198.51.100.1", "a") // The last answer holds.
		f.logged(1, "WARN", "failed", "addresses=198.51.100.1", "33 addresses")
	})
}

func TestRemovedPeerHasNoAddressAtOnce(t *testing.T) {
	run(t, func(d *fakeDNS) { d.set("a.example", "192.0.2.1"); d.set("b.example", "192.0.2.1") }, []string{"a a.example 192.0.2.8", "b b.example"}, func(f *fixture) {
		f.owner("192.0.2.1", "")
		f.dns.slow(time.Second)
		f.book.Refresh() // The lookups are under way when the peer goes.
		synctest.Wait()
		f.book.Publish(registry(f.T, "b b.example"))
		f.owner("192.0.2.8", "")
		f.owner("192.0.2.1", "b")
		f.book.Publish(registry(f.T))
		f.owner("192.0.2.1", "")
		f.pass(time.Minute)
		f.owner("192.0.2.1", "")
	})
}

// A peer that is back does not get the answer of a lookup from before.
func TestPeerIsBackDuringALookup(t *testing.T) {
	run(t, func(d *fakeDNS) { d.set("a.example", "192.0.2.1"); d.slow(2 * time.Second) }, []string{"a a.example"}, func(f *fixture) {
		f.pass(time.Second)
		f.book.Publish(registry(f.T))
		f.book.Publish(registry(f.T, "a a.example"))
		f.pass(time.Second)
		f.owner("192.0.2.1", "")
		f.pass(time.Second)
		f.owner("192.0.2.1", "a")
	})
}

func TestNameMovesToAnotherPeer(t *testing.T) {
	run(t, func(d *fakeDNS) { d.set("a.example", "192.0.2.1") }, []string{"a a.example"}, func(f *fixture) {
		f.book.Publish(registry(f.T, "b a.example"))
		f.owner("192.0.2.1", "b")
	})
}

// Sessions ask while the registry and the answers change. The race detector
// does the checking.
func TestQuestionsDuringChanges(t *testing.T) {
	run(t, func(d *fakeDNS) { d.set("a.example", "192.0.2.1") }, []string{"a a.example"}, func(f *fixture) {
		var sessions sync.WaitGroup
		for range 4 {
			sessions.Go(func() {
				for range 200 {
					if peer, found := f.book.Peer(netip.MustParseAddr("192.0.2.1")); found && peer != "a" {
						f.Errorf("the address belongs to %q", peer)
					}
				}
			})
		}
		for range 50 {
			f.book.Publish(registry(f.T, "a a.example", "b b.example"))
			f.book.Refresh()
			f.book.Publish(registry(f.T))
		}
		sessions.Wait()
	})
}

// Stop cuts lookups off, which is no failure of theirs, and none start after it.
func TestStop(t *testing.T) {
	run(t, func(d *fakeDNS) { d.slow(10 * time.Second) }, []string{"a a.example"}, func(f *fixture) {
		start := time.Now()
		f.book.Stop()
		if waited := time.Since(start); waited != 0 {
			f.Errorf("Stop waited for %s", waited)
		}
		f.book.Refresh()
		f.book.Publish(registry(f.T, "b b.example"))
		f.pass(time.Hour)
		f.logged(0, "failed")
		if f.dns.count("a.example") != 1 || f.dns.count("b.example") != 0 {
			f.Errorf("lookups after the stop: %v", f.dns.asked)
		}
	})
}
