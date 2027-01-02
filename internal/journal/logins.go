package journal

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/metadata"
)

const (
	// The actions of entries about logins. They are no control actions.
	loginAction       = "login"
	logoutAction      = "logout"
	failedLoginAction = "login.failed"
	sessionsAction    = "session.end"

	// limitAction says that more logins came in a day than are entered.
	limitAction = "login.limit"

	// maxLogins is how many logins and logouts of one reader or peer are entered in a day.
	// Else one with a script could drive out those of all others.
	maxLogins = 50
	// maxAdminLogins is the same for an admin.
	maxAdminLogins = 200
	// maxAddresses is how many addresses of a service have an entry of their own in an hour.
	maxAddresses = 20
	// maxNames is how many names an entry remembers, and as many wait to be looked up.
	maxNames = 100
	// maxOthers is how many of the other addresses are told apart.
	maxOthers = 10_000
	// maxEntries is how many entries wait if the store fails: those of a day.
	maxEntries = 24 * 5 * (maxAddresses + 1)

	otherAddresses = "other addresses"
	wrongPassword  = "wrong name or password"
)

// KindOf returns the kind of the entries with an action, if it is one of logins.
func KindOf(action string) (kind metadata.JournalKind, found bool) {
	switch action {
	case loginAction, logoutAction, limitAction, sessionsAction:
		return metadata.LoginEntry, true
	case failedLoginAction:
		return metadata.FailedLoginEntry, true
	}
	return "", false
}

// AdminLogin enters a login to the web admin interface, for a number of times a day. details
// says more, as name=value.
func (w *Writer) AdminLogin(name, service string, addr netip.Addr, details string) {
	w.enterAdmin(loginEntry(loginAction, name, name, service, addr, details))
}

// AdminLogout enters that an admin has logged out, and counts as a login.
func (w *Writer) AdminLogout(name, service string, addr netip.Addr) {
	w.enterAdmin(loginEntry(logoutAction, name, name, service, addr, ""))
}

// ReaderLogin and ReaderLogout do the same for a reader, for a number of times a day.
func (w *Writer) ReaderLogin(name string, addr netip.Addr, details string) {
	w.enterSome(loginEntry(loginAction, control.ByReader+name, name, metadata.WebReaderService, addr, details))
}

func (w *Writer) ReaderLogout(name string, addr netip.Addr) {
	w.enterSome(loginEntry(logoutAction, control.ByReader+name, name, metadata.WebReaderService, addr, ""))
}

// PeerLogin enters that a login of a peer was used.
func (w *Writer) PeerLogin(peer, service string, addr netip.Addr, details string) {
	w.enterSome(loginEntry(loginAction, control.ByPeer+peer, peer, service, addr, details))
}

// SessionsEnded enters that by, or the user of a command, ended the sessions of an account.
func (w *Writer) SessionsEnded(by, user, name, service string, count int) {
	w.Enter(metadata.JournalEntry{Kind: metadata.LoginEntry, By: by, User: user, Action: sessionsAction,
		About: []string{name}, AboutCount: 1, Service: service, Count: count})
}

func (w *Writer) enterAdmin(entry metadata.JournalEntry) {
	if w != nil {
		w.enterUpTo(&w.adminLogins, entry)
	}
}

func (w *Writer) enterSome(entry metadata.JournalEntry) {
	if w != nil {
		w.enterUpTo(&w.logins, entry)
	}
}

// enterUpTo enters what limit lets through. In place of the first that it does not, there is
// an entry that says so, or somebody could hide a login behind many others.
func (w *Writer) enterUpTo(limit *Daily, entry metadata.JournalEntry) {
	may, exceeded := limit.take(entry.By, time.Now())
	if exceeded {
		entry.Action, entry.Details = limitAction, fmt.Sprintf("limit=%d", limit.Max)
	}
	if may || exceeded {
		w.Enter(entry)
	}
}

func loginEntry(action, by, name, service string, addr netip.Addr, details string) metadata.JournalEntry {
	return metadata.JournalEntry{Kind: metadata.LoginEntry, By: by, Action: action, About: []string{name}, AboutCount: 1,
		Service: service, Address: addr.Unmap().WithZone("").String(), Details: details}
}

// failures collects the failed logins in memory, since a stranger decides how many there
// are. An entry is for a service, an address and an hour. A restart begins new ones.
type failures struct {
	now      func() time.Time
	accounts func(service string, names []string) []string

	mu      sync.Mutex
	entries map[failureKey]*failure
	// gone are the readers whose logins are to be deleted.
	gone []string
}

type failureKey struct {
	service string
	hour    int64  // Since 1970.
	address string // As loginguard counts it, or otherAddresses.
}

type failure struct {
	failureKey
	id          int64 // In the store, or 0.
	changed     bool
	tries       int
	first, last time.Time
	lockout     bool
	// typed are names and how often they came, until it is known whether they are accounts.
	// Anything can be in them, also a password, so they go nowhere.
	typed map[string]int
	// names are those that are accounts, and unknown is how many tries were for others.
	names   []string
	unknown int
	// nameless is set if one of the names was a reader who is gone. The address could be
	// that of the reader.
	nameless bool
	others   map[string]bool // The addresses that otherAddresses stands for.
}

// FailedLogin counts a login that failed because of its name or its password.
func (w *Writer) FailedLogin(service, name string, addr netip.Addr) {
	if w == nil {
		return
	}
	f := &w.failures
	f.mu.Lock()
	defer f.mu.Unlock()
	now, address := f.now(), loginguard.AddressKey(addr)
	key := failureKey{service, now.Unix() / 3600, address}
	one := f.entries[key]
	if one == nil {
		if f.addresses(key) >= maxAddresses {
			key.address = otherAddresses
		}
		if one = f.entries[key]; one == nil {
			if len(f.entries) >= maxEntries {
				return
			}
			if f.entries == nil {
				f.entries = map[failureKey]*failure{}
			}
			one = &failure{failureKey: key, first: now, typed: map[string]int{}, others: map[string]bool{}}
			f.entries[key] = one
		}
	}
	if key.address == otherAddresses && len(one.others) < maxOthers {
		one.others[address] = true
	}
	one.tries, one.last, one.changed = one.tries+1, now, true
	if _, typed := one.typed[name]; typed || len(one.typed) < maxNames {
		one.typed[name]++
	}
}

// addresses requires the lock. It counts the entries of an hour that have an address.
func (f *failures) addresses(key failureKey) (count int) {
	for other := range f.entries {
		if other.service == key.service && other.hour == key.hour && other.address != otherAddresses {
			count++
		}
	}
	return count
}

// LockedOut notes that failed logins locked an address out. It takes the events of a
// loginguard.Counter.
func (w *Writer) LockedOut(event loginguard.Event) {
	if w == nil || !event.Locked || event.Refused > 0 {
		return
	}
	f := &w.failures
	f.mu.Lock()
	defer f.mu.Unlock()
	hour := f.now().Unix() / 3600
	for key, one := range f.entries {
		if key.hour == hour && (key.address == event.Address || one.others[event.Address]) {
			one.lockout, one.changed = true, true
		}
	}
}

// ForgetReader deletes the logins of a reader whose account is gone, soon and without a
// wait.
func (w *Writer) ForgetReader(name string) {
	if w == nil {
		return
	}
	f := &w.failures
	f.mu.Lock()
	for _, one := range f.entries {
		if one.service != metadata.ReaderService && one.service != metadata.WebReaderService {
			continue
		}
		if tries, typed := one.typed[name]; typed || slices.Contains(one.names, name) {
			delete(one.typed, name)
			one.unknown += tries
			one.names = slices.DeleteFunc(one.names, func(other string) bool { return other == name })
			one.nameless, one.changed = true, true
		}
	}
	f.gone = append(f.gone, name)
	f.mu.Unlock()
	select {
	case w.gone <- struct{}{}:
	default:
	}
}

// forgetReaders deletes from the store what ForgetReader was told. Before that, it writes
// the entries that were there already, or a login of the reader would come after it.
func (w *Writer) forgetReaders(ctx context.Context) {
	w.failures.mu.Lock()
	gone := w.failures.gone
	w.failures.gone = nil
	w.failures.mu.Unlock()
	if len(gone) == 0 {
		return
	}
	w.writeWaiting(ctx)
	var left []string
	for _, name := range gone {
		ctx, cancel := context.WithTimeout(ctx, writeTime)
		if err := w.store.ForgetReaderLogins(ctx, name); err != nil {
			slog.Warn("delete the logins of a removed reader from the journal", "error", err)
			left = append(left, name)
		}
		cancel()
	}
	w.failures.mu.Lock()
	w.failures.gone = append(left, w.failures.gone...)
	w.failures.mu.Unlock()
}

// writeFailures writes the entries that have changed. If that fails, they wait for the next
// time.
func (w *Writer) writeFailures(ctx context.Context) {
	f := &w.failures
	f.lookUp()
	changed, entries := f.take()
	if len(entries) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, writeTime)
	defer cancel()
	err := w.store.PutFailedLogins(ctx, entries)
	if err != nil {
		slog.Warn("write the failed logins to the journal", "error", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	hour := f.now().Unix() / 3600
	for i, one := range changed {
		one.id = entries[i].ID
		one.changed = one.changed || err != nil
	}
	maps.DeleteFunc(f.entries, func(key failureKey, one *failure) bool { return key.hour < hour && !one.changed && len(one.typed) == 0 })
}

// lookUp finds out which names are accounts. That may need a lock of the daemon, so it is
// not done while a login waits.
func (f *failures) lookUp() {
	typed := map[string]map[string]bool{} // By service.
	f.mu.Lock()
	for _, one := range f.entries {
		for name := range one.typed {
			if typed[one.service] == nil {
				typed[one.service] = map[string]bool{}
			}
			typed[one.service][name] = true
		}
	}
	f.mu.Unlock()
	accounts := map[string][]string{}
	for service, names := range typed {
		if f.accounts == nil {
			break
		}
		accounts[service] = f.accounts(service, slices.Sorted(maps.Keys(names)))
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, one := range f.entries {
		for name, tries := range one.typed {
			if !typed[one.service][name] {
				continue // It came meanwhile.
			}
			delete(one.typed, name)
			if !slices.Contains(accounts[one.service], name) || slices.Contains(f.gone, name) {
				one.unknown += tries
			} else if !slices.Contains(one.names, name) && len(one.names) < maxNames {
				one.names = append(one.names, name)
			}
		}
	}
}

// take returns the entries that have changed, the oldest first, as they are now.
func (f *failures) take() (changed []*failure, entries []*metadata.JournalEntry) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, one := range f.entries {
		if one.changed {
			one.changed = false
			changed = append(changed, one)
		}
	}
	slices.SortFunc(changed, func(a, b *failure) int {
		return cmp.Or(a.first.Compare(b.first), strings.Compare(a.service, b.service), strings.Compare(a.address, b.address))
	})
	for _, one := range changed {
		entries = append(entries, one.entry())
	}
	return changed, entries
}

func (f *failure) entry() *metadata.JournalEntry {
	var details []string
	if f.address == otherAddresses {
		more := ""
		if len(f.others) == maxOthers {
			more = " or more"
		}
		details = append(details, "addresses="+control.Quoted(fmt.Sprintf("%d%s", len(f.others), more)))
	}
	if f.unknown > 0 {
		details = append(details, fmt.Sprintf("unknown-names=%d", f.unknown))
	}
	if f.lockout {
		details = append(details, "lockout=yes")
	}
	names := slices.Sorted(slices.Values(f.names))
	address := f.address
	if f.nameless && address != otherAddresses {
		address = ""
	}
	return &metadata.JournalEntry{ID: f.id, Kind: metadata.FailedLoginEntry, At: f.first, Until: f.last, Action: failedLoginAction,
		About: names[:min(len(names), control.MaxThings)], AboutCount: len(names), Details: strings.Join(details, " "), Error: wrongPassword,
		Service: f.service, Address: address, Count: f.tries}
}
