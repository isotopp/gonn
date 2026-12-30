package metadata

import (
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
		{At: at, By: "command", Action: "group.apply", About: []string{"local.a", "local.b"}, AboutCount: 2, Details: "changes=2"},
		{At: at.Add(-time.Hour), By: "kris", Action: "reload", About: []string{}, Error: "no"}, // The clock was put back.
		{At: at, By: "kris", Action: "group.remove", About: []string{"local.a"}, AboutCount: 1},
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
		{JournalFilter{About: "local", Limit: 50}, nil},
		{JournalFilter{Action: "reload", Limit: 50}, []JournalEntry{added[1]}},
		{JournalFilter{Action: "group", Limit: 50}, nil},
		{JournalFilter{Since: at, Limit: 50}, []JournalEntry{added[2], added[0]}},
		{JournalFilter{Since: at.Add(1), Limit: 50}, nil},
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
INSERT INTO journal SELECT i, 0, 'old', 'reload', '[]', 0, '', '' FROM n`, MaxJournalEntries); err != nil {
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

// Version 17 is that of v0.7.0.
func TestSchema17IsMigrated(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), Filename)
	db, err := openDB("file:"+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), strings.TrimSuffix(schema, addJournal)+
		"INSERT INTO group_creations VALUES ('local.admin', 1, 'operator'); PRAGMA user_version = 17"); err != nil {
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
	if got, want := columns(t, store), columns(t, openJournal(t)); got != want {
		t.Errorf("migrated columns\n%s\nand those of a new file\n%s", got, want)
	}
	if creations, err := store.GroupCreations(t.Context()); err != nil || len(creations) != 1 {
		t.Errorf("creations %+v, %v", creations, err)
	}
	if err := store.AddJournalEntry(t.Context(), JournalEntry{By: "command", Action: "reload"}); err != nil {
		t.Error(err)
	}
}
