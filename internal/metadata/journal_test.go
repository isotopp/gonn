package metadata

import (
	"database/sql"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func openJournal(t *testing.T) *Store {
	t.Helper()
	store, err := Open(t.Context(), filepath.Join(t.TempDir(), Filename))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func TestTheJournalIsReadLatestFirstAndFiltered(t *testing.T) {
	t.Parallel()
	store := openJournal(t)
	at := time.Unix(1_800_000_000, 5)
	added := []JournalEntry{
		{Kind: ChangeEntry, At: at, By: "command", User: "alice", Action: "group.apply", About: []string{"local.a", "local.b"}, AboutCount: 2, Details: "changes=2", Old: "a", New: "b"},
		{Kind: OwnEntry, At: at.Add(-time.Hour), By: "kris", Action: "reload", About: []string{}, Error: "no"}, // The clock was put back.
		{Kind: ChangeEntry, At: at, By: "kris", Action: "group.remove", About: []string{"local.a"}, AboutCount: 1},
	}
	for i := range added {
		if err := store.AddJournalEntry(t.Context(), added[i]); err != nil {
			t.Fatal(err)
		}
		added[i].ID = int64(i + 1)
	}
	for _, test := range []struct {
		filter JournalFilter
		want   []JournalEntry
	}{
		{JournalFilter{Limit: 50}, []JournalEntry{added[2], added[1], added[0]}},
		{JournalFilter{Limit: 2}, []JournalEntry{added[2], added[1]}},
		{JournalFilter{By: "kris", Limit: 50}, []JournalEntry{added[2], added[1]}},
		{JournalFilter{About: "local.a", Limit: 50}, []JournalEntry{added[2], added[0]}},
		{JournalFilter{By: "command", About: "local.b", Limit: 50}, []JournalEntry{added[0]}},
		{JournalFilter{By: "command", Limit: 50}, []JournalEntry{added[0]}},
		{JournalFilter{By: "command (alice)", Limit: 50}, []JournalEntry{added[0]}},
		{JournalFilter{By: "alice", Limit: 50}, nil}, // An admin may have that name.
		{JournalFilter{By: "kris ()", Limit: 50}, nil},
		{JournalFilter{About: "local", Limit: 50}, nil},
		{JournalFilter{Action: "reload", Limit: 50}, []JournalEntry{added[1]}},
		{JournalFilter{Action: "group", Limit: 50}, nil},
		{JournalFilter{Since: at, Limit: 50}, []JournalEntry{added[2], added[0]}},
		{JournalFilter{Since: at.Add(1), Limit: 50}, nil},
		{JournalFilter{Kinds: []JournalKind{OwnEntry}, Limit: 50}, []JournalEntry{added[1]}},
		{JournalFilter{Kinds: []JournalKind{ChangeEntry, OwnEntry}, Limit: 2}, []JournalEntry{added[2], added[1]}},
		{JournalFilter{Kinds: []JournalKind{LoginEntry}, Limit: 50}, nil},
		{JournalFilter{Until: at, Limit: 50}, []JournalEntry{added[1]}},
		{JournalFilter{Since: at.Add(-time.Hour), Until: at.Add(1), By: "kris", Limit: 50}, []JournalEntry{added[2], added[1]}},
		// Nanoseconds in 64 bits do not reach these years.
		{JournalFilter{Since: time.Date(2, 1, 1, 0, 0, 0, 0, time.UTC), Until: time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC), Limit: 1}, []JournalEntry{added[2]}},
		{JournalFilter{Since: time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC), Limit: 50}, nil},
		{JournalFilter{Until: time.Date(2, 1, 1, 0, 0, 0, 0, time.UTC), Limit: 50}, nil},
	} {
		got, err := store.Journal(t.Context(), test.filter)
		if err != nil || !reflect.DeepEqual(got, test.want) {
			t.Errorf("Journal(%+v) = %+v, %v; want %+v", test.filter, got, err, test.want)
		}
	}
}

// Pages go by the ID, so an entry that arrives meanwhile moves nothing.
func TestTheJournalIsReadInPages(t *testing.T) {
	t.Parallel()
	store := openJournal(t)
	add := func(by string) {
		t.Helper()
		if err := store.AddJournalEntry(t.Context(), JournalEntry{By: by, Action: "reload"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, by := range []string{"kris", "zoe", "kris", "kris", "zoe"} {
		add(by)
	}
	page := func(filter JournalFilter) (ids []int64) {
		t.Helper()
		entries, err := store.Journal(t.Context(), filter)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			ids = append(ids, entry.ID)
		}
		return ids
	}
	if got := page(JournalFilter{Limit: 2}); !slices.Equal(got, []int64{5, 4}) {
		t.Errorf("the first page is %v", got)
	}
	add("kris")
	if got := page(JournalFilter{Before: 4, Limit: 2}); !slices.Equal(got, []int64{3, 2}) {
		t.Errorf("the second page is %v", got)
	}
	if got := page(JournalFilter{Before: 4, By: "kris", Limit: 2}); !slices.Equal(got, []int64{3, 1}) {
		t.Errorf("the second page of kris is %v", got)
	}
	if got := page(JournalFilter{Before: 1, Limit: 2}); got != nil {
		t.Errorf("before the first entry is %v", got)
	}
}

func TestTheJournalHasALimit(t *testing.T) {
	t.Parallel()
	store := openJournal(t)
	if _, err := store.db.ExecContext(t.Context(), `
WITH RECURSIVE n (i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
INSERT INTO journal (id, at, by, action, about, about_count, details, error) SELECT i, 0, 'old', 'reload', '[]', 0, '', '' FROM n`, MaxJournalEntries); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := store.AddJournalEntry(t.Context(), JournalEntry{By: "new", Action: "reload"}); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := store.Journal(t.Context(), JournalFilter{Limit: 2 * MaxJournalEntries})
	if err != nil || len(entries) != MaxJournalEntries {
		t.Fatalf("%d entries, %v; want %d", len(entries), err, MaxJournalEntries)
	}
	if first, last := entries[0], entries[len(entries)-1]; first.By != "new" || last.By != "old" || last.ID != 3 {
		t.Errorf("the latest is %+v, the oldest %+v", first, last)
	}
}

// However many of one kind there are, those of the others stay.
func TestAFullKindLeavesTheOthersAlone(t *testing.T) {
	t.Parallel()
	store := openJournal(t)
	add := func(kind JournalKind, by string) {
		t.Helper()
		if err := store.AddJournalEntry(t.Context(), JournalEntry{Kind: kind, By: by, Action: "reload"}); err != nil {
			t.Fatal(err)
		}
	}
	for kind := range journalLimits {
		add(kind, "first")
	}
	limit := journalLimits[FailedLoginEntry].entries
	if _, err := store.db.ExecContext(t.Context(), `
WITH RECURSIVE n (i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
INSERT INTO journal (kind, at, by, action, about, about_count, details, error) SELECT 'failed-login', 0, 'flood', 'login', '[]', 0, '', '' FROM n`, limit); err != nil {
		t.Fatal(err)
	}
	add(FailedLoginEntry, "last")
	for kind := range journalLimits {
		entries, err := store.Journal(t.Context(), JournalFilter{Kinds: []JournalKind{kind}, Limit: 2 * limit})
		if err != nil {
			t.Fatal(err)
		}
		if kind == FailedLoginEntry {
			if len(entries) != limit || entries[0].By != "last" || entries[limit-1].By != "flood" {
				t.Errorf("%d failed logins, from %q to %q; want %d", len(entries), entries[0].By, entries[len(entries)-1].By, limit)
			}
		} else if len(entries) != 1 || entries[0].By != "first" {
			t.Errorf("%s has %+v", kind, entries)
		}
	}
	if err := store.AddJournalEntry(t.Context(), JournalEntry{Kind: "other"}); err == nil {
		t.Error("an entry of an unknown kind was taken")
	}
}

// Logins go when they are old. The time of the last one counts. Changes stay.
func TestTheJournalForgetsOldLogins(t *testing.T) {
	t.Parallel()
	store := openJournal(t)
	now := time.Unix(1_800_000_000, 0)
	old := now.Add(-JournalAge - time.Second)
	for _, entry := range []JournalEntry{
		{Kind: ChangeEntry, At: old, By: "old change"},
		{Kind: OwnEntry, At: old, By: "old own"},
		{Kind: LoginEntry, At: old, By: "old login"},
		{Kind: LoginEntry, At: now.Add(-JournalAge), By: "login"},
		{Kind: FailedLoginEntry, At: old, Until: old, By: "old failure"},
		{Kind: FailedLoginEntry, At: old, Until: now, By: "failure", Count: 3},
	} {
		if err := store.AddJournalEntry(t.Context(), entry); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.ExpireJournal(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	entries, err := store.Journal(t.Context(), JournalFilter{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, entry := range entries {
		left = append(left, entry.By)
	}
	if want := []string{"failure", "login", "old own", "old change"}; !slices.Equal(left, want) {
		t.Errorf("left are %q; want %q", left, want)
	}
	// It is also found by a time between its first and its last login.
	if entries, err := store.Journal(t.Context(), JournalFilter{Since: now.Add(-time.Hour), Limit: 50}); err != nil || len(entries) != 1 || entries[0].Count != 3 || !entries[0].Until.Equal(now) {
		t.Errorf("since an hour ago: %+v, %v", entries, err)
	}
}

// Where readers log in from is forgotten sooner than the login, and that of admins is not.
func TestTheJournalForgetsAddressesOfReaders(t *testing.T) {
	t.Parallel()
	store := openJournal(t)
	now := time.Unix(1_800_000_000, 0)
	for _, at := range []time.Time{now.Add(-ReaderAddressAge - time.Second), now.Add(-ReaderAddressAge)} {
		for _, entry := range []JournalEntry{
			{Kind: LoginEntry, Service: WebReaderService}, {Kind: FailedLoginEntry, Service: ReaderService}, {Kind: LoginEntry, Service: "admin"},
			{Kind: FailedLoginEntry, Service: TransitService}, {Kind: FailedLoginEntry, Service: TransitService, About: []string{"peer.example"}, AboutCount: 1},
		} {
			entry.At, entry.Address = at, "192.0.2.1"
			if err := store.AddJournalEntry(t.Context(), entry); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := store.ExpireJournal(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	entries, err := store.Journal(t.Context(), JournalFilter{Limit: 50})
	if err != nil || len(entries) != 10 {
		t.Fatalf("%d entries, %v", len(entries), err)
	}
	for _, entry := range entries {
		if gone := entry.ID == 1 || entry.ID == 2 || entry.ID == 4; gone != (entry.Address == "") {
			t.Errorf("%+v", entry)
		}
	}
}

// The journal of a file from v0.10.0 shows the same as before, all of it as changes.
func TestTheJournalFromVersion20StaysAsItIs(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), Filename)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), strings.TrimSuffix(schema, addPendingTotals+addJournalKinds)+`
INSERT INTO journal VALUES (7, 1800000000000000005, 'kris', 'group.apply', '["local.a","local.b"]', 25, 'changes=25', '');
INSERT INTO journal VALUES (8, 1800000001000000000, 'command', 'reload', '[]', 0, '', 'no');
PRAGMA user_version = 20`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	want := []JournalEntry{
		{ID: 8, Kind: ChangeEntry, At: time.Unix(1_800_000_001, 0), By: "command", Action: "reload", About: []string{}, Error: "no"},
		{ID: 7, Kind: ChangeEntry, At: time.Unix(1_800_000_000, 5), By: "kris", Action: "group.apply", About: []string{"local.a", "local.b"}, AboutCount: 25, Details: "changes=25"},
	}
	if got, err := store.Journal(t.Context(), JournalFilter{Limit: 50}); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("the journal is %+v, %v; want %+v", got, err, want)
	}
}
