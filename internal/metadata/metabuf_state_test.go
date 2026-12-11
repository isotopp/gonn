package metadata

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// A schema 8 database gains an empty metabuf_state table. A metabuf's turn
// is stored, replaced on the next switch, survives a reopen, and can be
// cleared.
func TestMetabufTurnUpgradeFromSchemaEight(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "version-eight.sqlite")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.ExecContext(ctx, initialSchema+availabilityMigration+expiryMigration+groupNumberMigration+ownershipMigration+`
PRAGMA user_version = 8;
INSERT INTO history (message_id, posted_at, posted_ns, arrived_at, arrived_ns)
VALUES ('<legacy@example.net>', 1740123000, 0, 1740123001, 0);
`); err != nil {
		_ = legacy.Close()
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}
	open := func() *Store {
		t.Helper()
		db, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	db := open()
	if known, err := db.Known(ctx, "<legacy@example.net>"); err != nil || !known {
		t.Fatalf("legacy history was lost: %v, %v", known, err)
	}
	if turn, found, err := db.MetabufTurn(ctx, "news"); err != nil || found {
		t.Fatalf("upgraded database has a turn for news: %+v, %v, %v", turn, found, err)
	}
	if err := db.SetMetabufTurn(ctx, "news", MetabufTurn{Member: "first", End: 4096}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetMetabufTurn(ctx, "news", MetabufTurn{Member: "second", End: 8192}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetMetabufTurn(ctx, "other", MetabufTurn{Member: "other", End: 100}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db = open()
	defer db.Close()
	if turn, found, err := db.MetabufTurn(ctx, "news"); err != nil || !found || turn != (MetabufTurn{Member: "second", End: 8192}) {
		t.Fatalf("news turn after reopen = %+v, %v, %v", turn, found, err)
	}
	if err := db.DeleteMetabufState(ctx, "news"); err != nil {
		t.Fatal(err)
	}
	if turn, found, err := db.MetabufTurn(ctx, "news"); err != nil || found {
		t.Fatalf("cleared news turn = %+v, %v, %v", turn, found, err)
	}
	if turn, found, err := db.MetabufTurn(ctx, "other"); err != nil || !found || turn != (MetabufTurn{Member: "other", End: 100}) {
		t.Fatalf("clearing news changed other: %+v, %v, %v", turn, found, err)
	}
}

// A metabuf's ring horizon starts at zero. Clearing overwritten references
// raises it to the newest of them and never lowers it. Turn switches keep
// it, and a reopen finds it again.
func TestRingHorizonRisesWithOverwrittenReferences(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "horizon.sqlite")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	horizon := func(metabuf string, want int64) {
		t.Helper()
		if got, err := db.MetabufHorizon(ctx, metabuf); err != nil || got != want {
			t.Fatalf("%s horizon = %d, %v; want %d", metabuf, got, err, want)
		}
	}
	overwritten := func(metabuf string, ids ...int64) {
		t.Helper()
		var refs []BufferReference
		for _, id := range ids {
			refs = append(refs, BufferReference{HistoryID: id})
		}
		if _, err := db.ClearOverwrittenReferences(ctx, metabuf, refs); err != nil {
			t.Fatal(err)
		}
	}
	horizon("news", 0)
	if err := db.SetMetabufTurn(ctx, "news", MetabufTurn{Member: "first", End: 4096}); err != nil {
		t.Fatal(err)
	}
	horizon("news", 0)
	overwritten("news", 7, 12, 9)
	horizon("news", 12)
	overwritten("news", 3)
	horizon("news", 12)
	if err := db.SetMetabufTurn(ctx, "news", MetabufTurn{Member: "second", End: 8192}); err != nil {
		t.Fatal(err)
	}
	horizon("news", 12)
	if err := db.SetMetabufTurn(ctx, "other", MetabufTurn{Member: "other", End: 100}); err != nil {
		t.Fatal(err)
	}
	horizon("other", 0)

	// Without a recorded turn there is nothing to raise. No row is created,
	// so the metabuf still starts a fresh turn.
	overwritten("missing", 5)
	horizon("missing", 0)
	if turn, found, err := db.MetabufTurn(ctx, "missing"); err != nil || found {
		t.Fatalf("raising the horizon recorded a turn: %+v, %v, %v", turn, found, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if db, err = Open(ctx, path); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	horizon("news", 12)
}
