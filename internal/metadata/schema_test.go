package metadata_test

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/isotopp/gonn/internal/metadata"
)

// oldDatabase makes a database with the schema of revision 6f5e521 in a new
// directory. Like one whose daemon was killed, it has a log that SQLite has
// not copied into the file.
func oldDatabase(t *testing.T) string {
	t.Helper()
	schema, err := os.ReadFile(filepath.Join("..", "..", "tests", "testdata", "metadata-14.sql"))
	if err != nil {
		t.Fatal(err)
	}
	made := filepath.Join(t.TempDir(), metadata.Filename)
	db, err := sql.Open("sqlite", made)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, statement := range []string{
		string(schema), "PRAGMA journal_mode = WAL",
		"INSERT INTO group_creations (name, created, creator) VALUES ('local.old', 1, 'operator')",
	} {
		if _, err := db.ExecContext(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	// Closing the database would copy its log.
	path := filepath.Join(t.TempDir(), metadata.Filename)
	for _, suffix := range []string{"", "-wal", "-shm"} {
		data, err := os.ReadFile(made + suffix)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path+suffix, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func checksums(t *testing.T, dir string) map[string][32]byte {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	sums := map[string][32]byte{}
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		sums[entry.Name()] = sha256.Sum256(data)
	}
	return sums
}

func TestOpenRefusesAnOlderSchemaAndChangesNothing(t *testing.T) {
	path := oldDatabase(t)
	before := checksums(t, filepath.Dir(path))
	_, err := metadata.Open(t.Context(), path)
	var old *metadata.OldSchemaError
	if !errors.As(err, &old) || old.Path != path || old.Version != 14 {
		t.Fatalf("Open = %v; want an OldSchemaError for version 14 of %s", err, path)
	}
	if after := checksums(t, filepath.Dir(path)); !maps.Equal(after, before) {
		t.Errorf("the refused Open changed the files: %d before, %d after", len(before), len(after))
	}
}

// A daemon that is killed before its first sync round leaves the version in
// the log alone.
func TestOpenRefusesAnOlderSchemaInTheLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), metadata.Filename)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(t.Context(), "PRAGMA journal_mode = WAL; PRAGMA user_version = 14"); err != nil {
		t.Fatal(err)
	}
	_, err = metadata.Open(t.Context(), path)
	if old := (*metadata.OldSchemaError)(nil); !errors.As(err, &old) || old.Version != 14 {
		t.Fatalf("Open = %v; want an OldSchemaError for version 14", err)
	}
}

func TestOpenRefusesANewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), metadata.Filename)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(t.Context(), "PRAGMA user_version = 1000"); err != nil {
		t.Fatal(err)
	}
	store, err := metadata.Open(t.Context(), path)
	if err == nil {
		_ = store.Close()
		t.Fatal("Open accepted a schema from the future")
	}
	if old := (*metadata.OldSchemaError)(nil); errors.As(err, &old) {
		t.Fatalf("Open = %v; want no OldSchemaError", err)
	}
}

func TestANewDatabaseHoldsNoArticles(t *testing.T) {
	path := filepath.Join(t.TempDir(), metadata.Filename)
	for range 2 { // A new one, and the same again.
		store, err := metadata.Open(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var tables string
	if err := db.QueryRowContext(t.Context(),
		"SELECT group_concat(name, ' ') FROM (SELECT name FROM sqlite_schema WHERE type = 'table' ORDER BY name)").Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if want := "applied_checkgroups applied_group_controls group_creations journal pending_controls pending_totals spam_counts spam_counts_key spam_hits spam_hours spam_rule_hits unknown_groups unknown_groups_key"; tables != want {
		t.Errorf("tables %q; want %q", tables, want)
	}
}
