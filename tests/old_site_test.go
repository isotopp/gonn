package tests

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gonn/internal/articles"
)

// Up to schema version 14, metadata.sqlite held the articles. gonn refuses to
// start on such a file and says what to delete. It deletes and changes nothing
// itself (US-08 of the article-store epic).

// makeOld gives the stopped site the metadata of revision 6f5e521 in place of
// its own: the schema of testdata/metadata-14.sql with the fixture articles up
// to last, and no article store. The buffers and the queues have had the same
// format since. As after a kill, part of the database is still in its log.
func (f *ringFixture) makeOld(last int) {
	f.t.Helper()
	db := f.openArticles()
	type row struct {
		id     string
		buffer [16]byte
		at     int64
		length int64
	}
	var rows []row
	for i := range last + 1 {
		token, err := db.Token(f.t.Context(), ringID(i))
		if err != nil {
			f.t.Fatal(err)
		}
		rows = append(rows, row{ringID(i), token.BufferID, token.Position, token.Length})
	}
	if err := db.Close(); err != nil {
		f.t.Fatal(err)
	}
	storage := filepath.Join(f.site, "storage")
	if err := os.RemoveAll(filepath.Join(storage, articles.Dirname)); err != nil {
		f.t.Fatal(err)
	}
	schema, err := os.ReadFile(filepath.Join("testdata", "metadata-14.sql"))
	if err != nil {
		f.t.Fatal(err)
	}
	made := filepath.Join(f.t.TempDir(), "metadata.sqlite")
	old, err := sql.Open("sqlite", made)
	if err != nil {
		f.t.Fatal(err)
	}
	defer old.Close()
	old.SetMaxOpenConns(1)
	exec := func(query string, args ...any) {
		f.t.Helper()
		if _, err := old.ExecContext(f.t.Context(), query, args...); err != nil {
			f.t.Fatal(err)
		}
	}
	exec(string(schema))
	exec("PRAGMA journal_mode = WAL")
	for i, r := range rows {
		exec("INSERT INTO history VALUES (?, ?, ?, 0, ?, 0)", i+1, r.id, f.date.Unix(), f.date.Unix())
		exec("INSERT INTO articles VALUES (?, ?, ?, ?, NULL, x'', x'', x'', x'', 0)", i+1, r.buffer[:], r.at, r.length)
		exec("INSERT INTO article_groups VALUES (?, 0, 'local.carried', 1, ?)", i+1, i+1)
	}
	exec("INSERT INTO group_number_high_water VALUES ('local.carried', ?)", len(rows))
	// Closing the database would copy its log, so its files are taken now.
	for _, suffix := range []string{"", "-wal", "-shm"} {
		copyFixtureFile(f.t, made+suffix, filepath.Join(storage, "metadata.sqlite"+suffix))
	}
}

// siteFiles returns every file of the site but the lock: the small ones with
// their checksum, and a large buffer with its time of change.
func siteFiles(t *testing.T, site string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(site, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || entry.Name() == ".serve.lock" {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Size() > 10<<20 {
			files[path] = fmt.Sprint(info.Size(), info.ModTime())
			return nil
		}
		data, err := os.ReadFile(path)
		files[path] = fmt.Sprintf("%d %x", len(data), sha256.Sum256(data))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestOldMetadataDatabaseStopsTheStart(t *testing.T) {
	t.Parallel()
	f := newRecoveryFixture(t)
	f.file(0, 2)
	f.stop()
	f.makeOld(2)
	// The queue of a peer that is gone is listed too, other files are not.
	for _, name := range []string{"gone.sqlite", "notes"} {
		if err := os.WriteFile(filepath.Join(f.site, "storage", "queues", name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	before := siteFiles(t, f.site)

	output := serveFails(t, f.binary, f.site)
	for _, want := range []string{"is from an older gonn", "schema version 14", "cannot be used", "nothing was changed"} {
		if !strings.Contains(output, want) {
			t.Errorf("the refused start does not say %q:\n%s", want, output)
		}
	}
	if after := siteFiles(t, f.site); !maps.Equal(after, before) {
		t.Fatalf("the refused start changed the site:\nbefore %v\nafter  %v", before, after)
	}

	// The operator deletes the files that the message lists, one on a line.
	deleted := map[string]bool{}
	for line := range strings.Lines(output) {
		if path, found := strings.CutPrefix(strings.TrimSuffix(line, "\n"), "  "); found {
			if err := os.Remove(path); err != nil {
				t.Fatalf("the message lists a file that cannot be deleted: %v\n%s", err, output)
			}
			relative, err := filepath.Rel(f.site, path)
			if err != nil {
				t.Fatal(err)
			}
			deleted[relative] = true
		}
	}
	want := map[string]bool{
		"storage/metadata.sqlite": true, "storage/metadata.sqlite-wal": true, "storage/metadata.sqlite-shm": true,
		"storage/queues/down.sqlite": true, "storage/queues/gone.sqlite": true,
	}
	if !maps.Equal(deleted, want) {
		t.Fatalf("the message lists %v; want %v", deleted, want)
	}

	f.start()
	f.expectUnavailable(0, 1, 2)
	if got, want := f.groupStatus(), "211 0 1 0 local.carried"; got != want {
		t.Errorf("GROUP after the new start: %q, want %q", got, want)
	}
	// History is empty, so the same articles are taken again, behind their
	// old copies in the buffer, and go to the downstream once.
	f.file(1, 3)
	f.expectRetrievable(1, 2, 3)
	f.expectUnavailable(0)
	if got, want := f.articleAt(1), ringID(1); got != want {
		t.Errorf("article 1 of the group is %q, want %s", got, want)
	}
	f.expectDelivered(1, 2, 3)
}
