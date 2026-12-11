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
