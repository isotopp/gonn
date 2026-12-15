package tests

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A corrupt metadata database stops the daemon at its start, with a message
// that names the file and SQLite's reason, and the file stays as it was:
// gonn neither repairs it nor puts a new empty database in its place, so
// the operator can still restore it (US-05 of the test review). A corrupt
// peer queue does not stop the start; outbound_failure_test.go shows what
// it does.

// corruptions damage a metadata database that the daemon closed cleanly.
var corruptions = []struct {
	name string
	// reason is SQLite's text for the damage.
	reason  string
	corrupt func(t *testing.T, path string)
}{
	{"header overwritten", "file is not a database (26)", func(t *testing.T, path string) {
		overwrite(t, path, 0, bytes.Repeat([]byte("garbage!"), 16))
	}},
	{"truncated", "database disk image is malformed (11)", func(t *testing.T, path string) {
		// The header and the first schema page survive; the tables do not.
		if err := os.Truncate(path, 8192); err != nil {
			t.Fatal(err)
		}
	}},
}

func TestCorruptMetadataDatabaseStopsTheStart(t *testing.T) {
	t.Parallel()
	for _, c := range corruptions {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			binary := buildControlTestBinary(t)
			site := shortControlTestDir(t)
			initControlTestSite(t, binary, site)
			startControlTestDaemon(t, binary, site)()
			path := filepath.Join(site, "storage", "metadata.sqlite")
			good, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			c.corrupt(t, path)
			before := storageFiles(t, site)

			output := serveFails(t, binary, site)
			if want := fmt.Sprintf("open metadata database %q: %s", path, c.reason); !strings.Contains(output, want) {
				t.Fatalf("serve with a corrupt metadata database:\n%s\nwant %q", output, want)
			}
			if after := storageFiles(t, site); !slices.Equal(after, before) {
				t.Fatalf("the refused start changed the storage directory:\nbefore %v\nafter  %v", before, after)
			}

			// The operator restores the file, and the daemon starts.
			if err := os.WriteFile(path, good, 0600); err != nil {
				t.Fatal(err)
			}
			startControlTestDaemon(t, binary, site)()
		})
	}
}

// A database whose header and schema are intact but whose tables are
// damaged opens: SQLite finds the damage only when a query reads the
// damaged pages. The integrity check at the start (metadata.check-at-start)
// reads them all, and stops the start.
func TestMetadataDatabaseWithDamagedTablesStopsTheStart(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	startControlTestDaemon(t, binary, site)()
	damageTables(t, site)
	before := storageFiles(t, site)
	output := serveFails(t, binary, site)
	if want := "database disk image is malformed"; !strings.Contains(output, want) {
		t.Fatalf("serve with damaged tables:\n%s\nwant %q", output, want)
	}
	if after := storageFiles(t, site); !slices.Equal(after, before) {
		t.Fatalf("the refused start changed the storage directory:\nbefore %v\nafter  %v", before, after)
	}
}

// With the check at the start turned off, a daemon starts on damaged
// tables, and gonn storage check finds the damage and fails the metadata
// store. On a sound database it reports ok and changes nothing.
func TestStorageCheckFindsDamagedTables(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	if output := controlTestCommand(t, binary, site, true, "storage", "check"); !strings.HasPrefix(output, "metadata database ok, checked in ") {
		t.Fatalf("storage check of a sound database:\n%s", output)
	}
	if line := admissionLine(t, binary, site); !strings.HasPrefix(line, "admission: running") {
		t.Fatalf("after a passed check %s; want running", line)
	}
	stop()

	damageTables(t, site)
	setDaemonEnv(t, "GONN_METADATA_CHECK_AT_START", "false")
	defer startControlTestDaemon(t, binary, site)()
	output := controlTestCommand(t, binary, site, false, "storage", "check")
	for _, want := range []string{"database disk image is malformed", "admission stopped until a restart"} {
		if !strings.Contains(output, want) {
			t.Fatalf("storage check of damaged tables:\n%s\nwant %q", output, want)
		}
	}
	if line := admissionLine(t, binary, site); !strings.Contains(line, "failed") || !strings.Contains(line, "metadata") {
		t.Fatalf("after a failed check %s; want the metadata store failed", line)
	}
}

// admissionLine is the admission line of gonn stats.
func admissionLine(t *testing.T, binary, site string) string {
	t.Helper()
	stats := controlTestCommand(t, binary, site, true, "stats")
	for line := range strings.Lines(stats) {
		if strings.HasPrefix(line, "admission:") {
			return strings.TrimSpace(line)
		}
	}
	t.Fatalf("gonn stats has no admission line:\n%s", stats)
	return ""
}

// damageTables overwrites the root page of every table and index in the
// site's stopped metadata database. The pages of the schema stay intact.
func damageTables(t *testing.T, site string) {
	t.Helper()
	path := filepath.Join(site, "storage", "metadata.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.QueryContext(t.Context(), "SELECT rootpage FROM sqlite_schema WHERE rootpage > 0")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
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
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for _, root := range roots {
		overwrite(t, path, (root-1)*4096, bytes.Repeat([]byte{0xde, 0xad}, 2048))
	}
}

// overwrite writes data into the file at offset.
func overwrite(t *testing.T, path string, offset int64, data []byte) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteAt(data, offset); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

// storageFiles lists the files of the site's storage directory with their
// sizes, and for the metadata database's files also their checksums. A
// cycbuff is listed by size only: it is 1 GiB.
func storageFiles(t *testing.T, site string) []string {
	t.Helper()
	dir := filepath.Join(site, "storage")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		file := fmt.Sprintf("%s %d", entry.Name(), info.Size())
		if strings.HasPrefix(entry.Name(), "metadata.sqlite") {
			data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
			if err != nil {
				t.Fatal(err)
			}
			file += fmt.Sprintf(" %x", sha256.Sum256(data))
		}
		files = append(files, file)
	}
	return files
}
