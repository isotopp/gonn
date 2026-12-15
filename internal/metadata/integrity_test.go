package metadata

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestQuickCheckPassesASoundDatabase(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), Filename))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.QuickCheck(ctx); err != nil {
		t.Fatalf("QuickCheck of a new database: %v", err)
	}
}

// A database whose header and schema are intact opens even when its
// tables are damaged; QuickCheck finds the damage.
func TestQuickCheckFindsDamagedTables(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), Filename)
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	// The root page of every table and index. The schema has pages of its
	// own, the first and any it overflows to, which stay intact.
	rows, err := store.db.QueryContext(ctx, "SELECT rootpage FROM sqlite_schema WHERE rootpage > 0")
	if err != nil {
		t.Fatal(err)
	}
	var roots []int64
	for rows.Next() {
		var root int64
		if err := rows.Scan(&root); err != nil {
			t.Fatal(err)
		}
		roots = append(roots, root)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, root := range roots {
		if _, err := file.WriteAt(bytes.Repeat([]byte{0xde, 0xad}, 2048), (root-1)*4096); err != nil {
			t.Fatal(err)
		}
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	store, err = Open(ctx, path)
	if err != nil {
		t.Fatalf("Open of a database with damaged tables: %v; the test needs it to open", err)
	}
	defer store.Close()
	err = store.QuickCheck(ctx)
	if !errors.Is(err, ErrDamaged) {
		t.Fatalf("QuickCheck of damaged tables = %v, want ErrDamaged", err)
	}
	t.Log(err)
}
