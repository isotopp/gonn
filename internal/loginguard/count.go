package loginguard

import (
	"log/slog"
	"net/netip"
	"sync"
	"time"
)

// Service is where a login came in.
type Service uint8

const (
	// Transit and ReaderNNTP are the two modes of NNTP.
	Transit Service = iota
	ReaderNNTP
	// WebReader, AdminWeb and PeerWeb are the interfaces on the web. The last is the
	// peers' app and API.
	WebReader
	AdminWeb
	PeerWeb
	services
)

// Services lists the services in the order they are reported.
var Services = [services]Service{Transit, ReaderNNTP, WebReader, AdminWeb, PeerWeb}

// String is the label of the service.
func (s Service) String() string {
	return [services]string{"transit", "reader", "web_reader", "admin", "peer"}[s]
}

// Result is how a login ended.
type Result uint8

const (
	// OK had the right password, and Failed an unknown name or a wrong password.
	OK Result = iota
	Failed
	// LockedOut came from an address that is locked out. Its password was not checked.
	LockedOut
	// Busy found no free slot for its password check in time.
	Busy
	results
)

// Results lists the results in the order they are reported.
var Results = [results]Result{OK, Failed, LockedOut, Busy}

// String is the label of the result.
func (r Result) String() string {
	return [results]string{"ok", "failed", "locked_out", "busy"}[r]
}

// Stats are the logins since the start by Service and Result, and the addresses that are
// locked out now.
type Stats struct {
	Logins [services][results]int64
	Locked int
}

// busyInterval is the least time between two log lines about logins of one service that
// found no free slot.
const busyInterval = time.Minute

// tally counts the logins. The zero value is ready to use.
type tally struct {
	mu     sync.Mutex
	logins [services][results]int64
	busy   [services]struct {
		count  int // since the last line
		addr   netip.Addr
		logged time.Time
	}
}

// Count counts a login from addr that has its answer. It logs those that found no free
// slot, at most once a minute for each service.
func (c *Counter) Count(service Service, result Result, addr netip.Addr) {
	t := &c.tally
	t.mu.Lock()
	defer t.mu.Unlock()
	t.logins[service][result]++
	if result == Busy {
		t.busy[service].count++
		t.busy[service].addr = addr
		t.logBusy(service, c.now())
	}
}

// logBusy logs what is not logged yet, unless the last line is too recent.
func (t *tally) logBusy(service Service, now time.Time) {
	busy := &t.busy[service]
	if busy.count == 0 || !busy.logged.IsZero() && now.Sub(busy.logged) < busyInterval {
		return
	}
	slog.Warn("logins find no free place", "service", service.String(), "count", busy.count, "addr", busy.addr.Unmap().String())
	busy.count, busy.logged = 0, now
}

// sweepBusy logs the rest, once its minute is over.
func (t *tally) sweepBusy(now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, service := range Services {
		t.logBusy(service, now)
	}
}

// Stats returns the numbers of now.
func (c *Counter) Stats() Stats {
	c.tally.mu.Lock()
	stats := Stats{Logins: c.tally.logins}
	c.tally.mu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for _, a := range c.addresses.entries {
		if now.Before(a.until) {
			stats.Locked++
		}
	}
	return stats
}
