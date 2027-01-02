package journal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/metadata"
)

// loginSite is a Writer on a real store, with a clock that the test sets, and the accounts
// alice and bob.
type loginSite struct {
	*testing.T
	*Writer
	store *metadata.Store
	now   time.Time
}

func newLoginSite(t *testing.T) *loginSite {
	t.Helper()
	store, err := metadata.Open(t.Context(), filepath.Join(t.TempDir(), metadata.Filename))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	s := &loginSite{T: t, store: store, now: time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)}
	s.Writer = New(store, func(_ string, names []string) []string {
		return slices.DeleteFunc(names, func(name string) bool { return name != "alice" && name != "bob" })
	})
	s.failures.now = func() time.Time { return s.now }
	return s
}

func (s *loginSite) entries(kind metadata.JournalKind) []metadata.JournalEntry {
	s.Helper()
	entries, err := s.store.Journal(s.Context(), metadata.JournalFilter{Kinds: []metadata.JournalKind{kind}, Limit: 1000})
	if err != nil {
		s.Fatal(err)
	}
	slices.Reverse(entries)
	return entries
}

func address(n int) netip.Addr { return netip.AddrFrom4([4]byte{192, 0, byte(n >> 8), byte(n)}) }

// 10,000 failures from 1,000 addresses in an hour are 21 entries for a service, and nothing
// is written but once a minute.
func TestAFloodOfFailedLoginsIsAFewEntries(t *testing.T) {
	t.Parallel()
	s := newLoginSite(t)
	services := []string{"admin", metadata.WebReaderService}
	for i := range 10_000 {
		for _, service := range services {
			s.FailedLogin(service, fmt.Sprintf("guess-%d", i), address(i%1000))
		}
		s.now = time.Date(2026, 12, 30, 14, 0, i*3600/10_000, 0, time.UTC)
		if i%167 == 0 {
			s.writeFailures(t.Context())
		}
	}
	s.writeFailures(t.Context())
	count, tries := map[string]int{}, map[string]int{}
	for _, entry := range s.entries(metadata.FailedLoginEntry) {
		count[entry.Service]++
		tries[entry.Service] += entry.Count
		if entry.Address == otherAddresses && (!strings.HasPrefix(entry.Details, "addresses=980 unknown-names=") || entry.Count != 9800) {
			t.Errorf("the others are %+v", entry)
		}
		if len(entry.About) != 0 {
			t.Errorf("a name that is no account is entered: %+v", entry)
		}
	}
	for _, service := range services {
		if count[service] != 21 || tries[service] != 10_000 {
			t.Errorf("%s has %d entries with %d tries; want 21 with 10000", service, count[service], tries[service])
		}
	}
	if len(s.failures.entries) != 42 {
		t.Errorf("%d in memory", len(s.failures.entries))
	}
	// The next hour begins anew, and the last one leaves the memory.
	s.now = s.now.Add(time.Hour)
	s.FailedLogin("admin", "alice", address(1))
	s.writeFailures(t.Context())
	if got := s.entries(metadata.FailedLoginEntry); len(got) != 43 || len(s.failures.entries) != 1 {
		t.Errorf("%d entries, and %d in memory", len(got), len(s.failures.entries))
	}
}

func TestAFailedLoginIsEnteredWithoutWhatWasTyped(t *testing.T) {
	t.Parallel()
	s := newLoginSite(t)
	begin := s.now
	from := netip.MustParseAddr("2001:db8:1:2:3::4")
	s.FailedLogin(metadata.ReaderService, "alice", from)
	s.writeFailures(t.Context())
	s.now = begin.Add(5 * time.Minute)
	s.FailedLogin(metadata.ReaderService, "my-secret-password", netip.MustParseAddr("2001:db8:1:2:9::9")) // The same network.
	s.FailedLogin(metadata.ReaderService, "alice", from)
	s.LockedOut(loginguard.Event{Address: loginguard.AddressKey(from), Locked: true})
	s.writeFailures(t.Context())
	want := []metadata.JournalEntry{{ID: 1, Kind: metadata.FailedLoginEntry, At: begin.Local(), Until: s.now.Local(), Action: "login.failed",
		About: []string{"alice"}, AboutCount: 1, Details: "unknown-names=1 lockout=yes", Error: "wrong name or password",
		Service: metadata.ReaderService, Address: "2001:db8:1:2::/64", Count: 3}}
	if got := s.entries(metadata.FailedLoginEntry); !reflect.DeepEqual(got, want) {
		t.Errorf("entered %+v; want %+v", got, want)
	}
	if text, _ := json.Marshal(s.entries(metadata.FailedLoginEntry)); strings.Contains(string(text), "my-secret") {
		t.Errorf("a typed name is in %s", text)
	}
}

// With an account go its logins, and its name and address in failed ones, also those that
// are not written yet.
func TestARemovedReaderLeavesNoLogins(t *testing.T) {
	t.Parallel()
	s := newLoginSite(t)
	s.ReaderLogin("alice", address(1), "")
	s.ReaderLogin("bob", address(2), "")
	s.AdminLogin("alice", "admin", address(3), "")
	s.writeWaiting(t.Context())
	s.FailedLogin(metadata.WebReaderService, "alice", address(1))
	s.FailedLogin(metadata.WebReaderService, "bob", address(1))
	s.FailedLogin(metadata.WebReaderService, "bob", address(2))
	s.FailedLogin("admin", "alice", address(3))
	s.writeFailures(t.Context())
	s.FailedLogin(metadata.ReaderService, "alice", address(1))
	s.ReaderLogout("alice", address(1))

	s.ForgetReader("alice")
	s.forgetReaders(t.Context())
	s.writeFailures(t.Context())
	s.FailedLogin(metadata.WebReaderService, "bob", address(1)) // The old entry goes on.
	s.writeFailures(t.Context())
	var got []string
	for _, kind := range []metadata.JournalKind{metadata.LoginEntry, metadata.FailedLoginEntry} {
		for _, entry := range s.entries(kind) {
			got = append(got, fmt.Sprintf("%s %s %v %q %d", entry.Service, entry.By, entry.About, entry.Address, entry.AboutCount))
		}
	}
	want := []string{
		`web-reader reader bob [bob] "192.0.0.2" 1`, `admin alice [alice] "192.0.0.3" 1`,
		`admin  [alice] "192.0.0.3" 1`, `web-reader  [bob] "" 1`, `web-reader  [bob] "192.0.0.2" 1`, `reader  [] "" 0`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("left:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

type brokenStore struct {
	LoginStore
	broken bool
}

func (s *brokenStore) PutFailedLogins(ctx context.Context, entries []*metadata.JournalEntry) error {
	if s.broken {
		return errors.New("fixture")
	}
	return s.LoginStore.PutFailedLogins(ctx, entries)
}

func (s *brokenStore) ForgetReaderLogins(ctx context.Context, name string) error {
	if s.broken {
		return errors.New("fixture")
	}
	return s.LoginStore.ForgetReaderLogins(ctx, name)
}

// What the store does not take waits for the next time.
func TestLoginsWaitForTheStore(t *testing.T) {
	t.Parallel()
	s := newLoginSite(t)
	store := &brokenStore{s.store, true}
	s.Writer.store = store
	s.ReaderLogin("alice", address(1), "")
	s.FailedLogin("admin", "bob", address(1))
	s.ForgetReader("alice")
	s.writeFailures(t.Context())
	s.forgetReaders(t.Context())
	s.now = s.now.Add(2 * time.Hour)
	s.writeFailures(t.Context())
	if len(s.entries(metadata.FailedLoginEntry)) != 0 || len(s.entries(metadata.LoginEntry)) != 1 {
		t.Fatal("the store is not broken")
	}
	store.broken = false
	s.writeFailures(t.Context())
	s.forgetReaders(t.Context())
	if len(s.entries(metadata.FailedLoginEntry)) != 1 || len(s.entries(metadata.LoginEntry)) != 0 || len(s.failures.entries) != 0 {
		t.Errorf("failed %+v, logins %+v", s.entries(metadata.FailedLoginEntry), s.entries(metadata.LoginEntry))
	}
}

// Nobody can drive out the logins of others, and nobody can hide a login behind many: one
// more entry says that there were more, and from where the first of them came.
func TestEachAccountHasOnlySomeLoginsADay(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		limit int
		login func(s *loginSite, from netip.Addr)
	}{
		"admin": {200, func(s *loginSite, from netip.Addr) {
			s.AdminLogin("kris", "admin", from, "")
			s.AdminLogout("kris", "admin", from)
		}},
		"reader": {50, func(s *loginSite, from netip.Addr) {
			s.ReaderLogin("alice", from, "")
			s.ReaderLogout("alice", from)
		}},
		"peer": {50, func(s *loginSite, from netip.Addr) { s.PeerLogin("alice", "management", from, "") }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newLoginSite(t)
			for range test.limit + 5 {
				test.login(s, address(1))
				s.writeWaiting(t.Context())
			}
			entries := s.entries(metadata.LoginEntry)
			if len(entries) != test.limit+1 {
				t.Fatalf("%d entries; want %d and one more", len(entries), test.limit)
			}
			first, last := entries[0], entries[test.limit]
			if first.Action != "login" || last.Action != "login.limit" || last.Details != fmt.Sprintf("limit=%d", test.limit) ||
				last.By != first.By || !slices.Equal(last.About, first.About) || last.Service != first.Service || last.Address != "192.0.0.1" {
				t.Errorf("the last entry is %+v", last)
			}
			s.AdminLogin("zoe", "admin", address(2), "")
			s.writeWaiting(t.Context())
			if got := len(s.entries(metadata.LoginEntry)); got != test.limit+2 {
				t.Errorf("%d entries after the login of another", got)
			}
		})
	}
}
