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

// A database whose header and schema page are intact opens even when its
// tables are damaged; QuickCheck finds the damage.
func TestQuickCheckFindsDamagedTables(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), Filename)
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// Every page after the first, which holds the header and the schema.
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteAt(bytes.Repeat([]byte{0xde, 0xad}, int(info.Size()-4096)/2), 4096); err != nil {
		t.Fatal(err)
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
