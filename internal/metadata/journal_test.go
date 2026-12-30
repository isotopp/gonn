package metadata

import (
	"path/filepath"
	"reflect"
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
	} {
		got, err := store.Journal(t.Context(), test.filter)
		if err != nil || !reflect.DeepEqual(got, test.want) {
			t.Errorf("Journal(%+v) = %+v, %v; want %+v", test.filter, got, err, test.want)
		}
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
