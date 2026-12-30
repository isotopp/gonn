package metadata

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A file of version 15, which gonn wrote up to v0.6.0, keeps its entries.
// They have no signature state, and any checked message of the same rank
// replaces them, as before.
func TestSchema15IsMigrated(t *testing.T) {
	schema, err := os.ReadFile(filepath.Join("..", "..", "tests", "testdata", "metadata-15.sql"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), Filename)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		string(schema),
		"INSERT INTO pending_controls (kind, scope, message_id, received, sender) VALUES ('newgroup', 'local.old', '<old@example.net>', 1, 'admin')",
		"INSERT INTO pending_controls (kind, scope, message_id, received, serial, posted, groups, groups_size) VALUES ('checkgroups', 'local', '<cg@example.net>', 2, '7', 5, 'local.old', 9)",
		"INSERT INTO group_creations VALUES ('local.admin', 1, 'operator')",
		"INSERT INTO applied_checkgroups VALUES ('comp', '3')",
	} {
		if _, err := db.ExecContext(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	fresh, err := Open(t.Context(), filepath.Join(t.TempDir(), Filename))
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	for range 2 { // The migration, and an ordinary start after it.
		store, err := Open(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		controls, err := store.PendingControls(t.Context(), 0)
		if err != nil || len(controls) != 2 || controls[0].MessageID != "<old@example.net>" || controls[0].Sender != "admin" ||
			controls[0].Signature != (Signature{}) || controls[1].Checkgroups.Serial != "7" {
			t.Fatalf("pending after the migration: %+v, %v", controls, err)
		}
		if serial, err := store.AppliedCheckgroupsSerial(t.Context(), "comp"); err != nil || serial != "3" {
			t.Fatalf("applied serial %q, %v", serial, err)
		}
		if names, scopes, err := store.ControlsNotBefore(t.Context(), time.Unix(0, 1)); err != nil || len(names)+len(scopes) != 0 {
			t.Fatalf("times after the migration: %v, %v, %v", names, scopes, err)
		}
		if got, want := columns(t, store), columns(t, fresh); got != want {
			t.Fatalf("migrated columns\n%s\nand those of a new file\n%s", got, want)
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// A file from version 16, which was never released, but which the operator's sites
// have, and those from versions 17 (v0.7.0), 18 (v0.8.0), 19 (never released), 20
// (v0.9.1 and v0.10.0) and 21 (never released) get what they lack.
func TestSchemas16To21AreMigrated(t *testing.T) {
	fresh, err := Open(t.Context(), filepath.Join(t.TempDir(), Filename))
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	for version, later := range map[int]string{
		16: addUnknownGroups + addSpam + addJournal + addSpamDropped + addPendingTotals + addJournalKinds,
		17: addSpam + addJournal + addSpamDropped + addPendingTotals + addJournalKinds,
		18: addJournal + addSpamDropped + addPendingTotals + addJournalKinds, 19: addSpamDropped + addPendingTotals + addJournalKinds,
		20: addPendingTotals + addJournalKinds, 21: addJournalKinds,
	} {
		path := filepath.Join(t.TempDir(), Filename)
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(t.Context(), strings.TrimSuffix(schema, later)+
			fmt.Sprintf("INSERT INTO group_creations VALUES ('local.admin', 1, 'operator'); PRAGMA user_version = %d", version)); err != nil {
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
		if got, want := columns(t, store), columns(t, fresh); got != want {
			t.Errorf("columns migrated from version %d\n%s\nand those of a new file\n%s", version, got, want)
		}
		if groups, err := store.GroupCreations(t.Context()); err != nil || len(groups) != 1 {
			t.Errorf("creations after the migration from version %d: %v, %v", version, groups, err)
		}
		if err := store.AddJournalEntry(t.Context(), JournalEntry{By: "command", Action: "reload"}); err != nil {
			t.Errorf("journal after the migration from version %d: %v", version, err)
		}
	}
}

// columns lists the columns of all tables with what defines them.
func columns(t *testing.T, store *Store) string {
	t.Helper()
	var list string
	err := store.db.QueryRowContext(t.Context(), `SELECT group_concat(line, char(10)) FROM (
SELECT m.name || ': ' || group_concat(c.name || ' ' || c.type || ' ' || c."notnull" || ' ' || c.pk || ' ' || coalesce(c.dflt_value, 'none'), ', ') AS line
FROM sqlite_schema m, pragma_table_info(m.name) c WHERE m.type = 'table' GROUP BY m.name ORDER BY m.name)`).Scan(&list)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// An entry gives way to a control with a signature of the same rank or a
// higher one, and never to one of a lower rank. A higher rank also wins
// against a larger serial, which anyone can write into a forged checkgroups.
func TestABetterSignatureStaysPending(t *testing.T) {
	store, err := Open(t.Context(), filepath.Join(t.TempDir(), Filename))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	at := time.Unix(1740000000, 0)
	put := func(control PendingControl, rank int, want PendingResult) {
		t.Helper()
		control.Signature = Signature{State: "state", Rank: rank, Key: "KEY", Reason: "reason"}
		got, err := store.PutPendingControl(context.Background(), control, 10, DefaultMaxPendingCheckgroupsBytes)
		if err != nil || got != want {
			t.Fatalf("put %s with rank %d: %d, %v; want %d", control.MessageID, rank, got, err, want)
		}
	}
	waits := func(id string, rank int) {
		t.Helper()
		control, found, err := store.PendingControl(t.Context(), id)
		if err != nil || !found || control.Signature != (Signature{State: "state", Rank: rank, Key: "KEY", Reason: "reason"}) {
			t.Fatalf("%s: %+v, %v, %v", id, control, found, err)
		}
	}
	newgroup := func(id string) PendingControl { return pendingControl("newgroup", "local.a", id, at) }
	put(newgroup("<1@example.net>"), 1, PendingStored)
	put(newgroup("<2@example.net>"), 0, PendingOutranked)
	waits("<1@example.net>", 1)
	put(newgroup("<3@example.net>"), 1, PendingStored)
	put(newgroup("<4@example.net>"), 2, PendingStored)
	waits("<4@example.net>", 2)

	list := func(id, serial string) PendingControl { return checkgroupsControl("local", id, serial, at, at) }
	put(list("<forged@example.net>", "999"), 0, PendingStored)
	put(list("<signed@example.net>", "5"), 2, PendingStored)
	put(list("<again@example.net>", "1000"), 0, PendingOutranked)
	put(list("<older@example.net>", "4"), 2, PendingSuperseded)
	waits("<signed@example.net>", 2)
}
