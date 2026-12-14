package tests

import (
	"bytes"
	"crypto/sha256"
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
		// The header and the schema page survive; the tables do not.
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
// damaged opens, and the daemon starts: SQLite finds the damage only when
// a query reads the damaged pages. Finding it at the start needs an
// integrity check, which reads the whole database.
func TestMetadataDatabaseWithDamagedTablesStopsTheStart(t *testing.T) {
	t.Parallel()
	t.Skip("gonn starts with damaged tables in metadata.sqlite: developer/improvement-plan.md, small open items, \"Damaged metadata tables at the start\"")
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	startControlTestDaemon(t, binary, site)()
	path := filepath.Join(site, "storage", "metadata.sqlite")
	// Every page after the first, which holds the header and the schema.
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	overwrite(t, path, 4096, bytes.Repeat([]byte{0xde, 0xad}, int(info.Size()-4096)/2))
	before := storageFiles(t, site)
	output := serveFails(t, binary, site)
	if want := "database disk image is malformed"; !strings.Contains(output, want) {
		t.Fatalf("serve with damaged tables:\n%s\nwant %q", output, want)
	}
	if after := storageFiles(t, site); !slices.Equal(after, before) {
		t.Fatalf("the refused start changed the storage directory:\nbefore %v\nafter  %v", before, after)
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
