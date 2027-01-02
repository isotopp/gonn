package site

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/controlkeys"
)

// entryNames returns the names in dir, sorted.
func entryNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

// TestMain has Init make small buffers, as nothing here fills them.
func TestMain(m *testing.M) {
	for i := range newBuffers {
		newBuffers[i].bytes = 1 << 20
	}
	os.Exit(m.Run())
}

func assertEntries(t *testing.T, dir string, want ...string) {
	t.Helper()
	if got := entryNames(t, dir); !slices.Equal(got, want) {
		t.Errorf("%s holds %q; want %q", dir, got, want)
	}
}

// Init puts the first buffer at the given storage path, writes that path to
// site.yaml as an absolute one, and keeps the site directory free of data.
// A relative path counts from the current directory, not from the site. A
// directory that exists keeps its mode.
func TestInitPutsTheStorageElsewhere(t *testing.T) {
	for _, tc := range []struct {
		name     string
		relative bool
		existing bool
		mode     os.FileMode
	}{
		{"absolute path of an empty directory", false, true, 0o750},
		{"relative path of a missing directory", true, false, 0o700},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			t.Chdir(base)
			dir := filepath.Join(base, "etc", "site")
			storage := filepath.Join(base, "data")
			if tc.existing {
				if err := os.Mkdir(storage, tc.mode); err != nil {
					t.Fatal(err)
				}
			}
			path := storage
			if tc.relative {
				path = "data"
			}
			if err := Init(dir, path, "", ""); err != nil {
				t.Fatal(err)
			}
			assertEntries(t, storage, "default.cycbuff", "junk.cycbuff", "spam.cycbuff")
			if info, err := os.Stat(storage); err != nil || info.Mode() != os.ModeDir|tc.mode {
				t.Errorf("%s: %v, %v; want a directory of mode %o", storage, info, err, tc.mode)
			}
			assertEntries(t, dir, controlkeys.KeyringFile, controlkeys.SettingsFile, "nnrp", "peers", File, storageFile, "tls")
			cfg, err := Read(dir)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Paths.Storage != storage {
				t.Errorf("paths.storage = %q; want %q", cfg.Paths.Storage, storage)
			}
		})
	}
}

// tree returns the path, mode and link target or content (of a small file) of everything
// below dir.
func tree(t *testing.T, dir string) []string {
	t.Helper()
	var all []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		line := path + " " + info.Mode().String()
		switch {
		case info.Mode().IsRegular() && info.Size() < 1<<20:
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			line += " " + string(data)
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			line += " " + target
		}
		all = append(all, line)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// Init refuses a storage path it cannot use before it makes anything, the
// site directory included, and names the path and the reason.
func TestInitRefusesAStoragePathAndMakesNothing(t *testing.T) {
	mkdir := func(t *testing.T, path string) {
		t.Helper()
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(t *testing.T, path string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("mine"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	symlink := func(t *testing.T, target, path string) {
		t.Helper()
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name          string
		site, storage string
		prepare       func(t *testing.T, base string)
		names         string // the path the error names
		reason        string
	}{
		{"it holds a file", "etc/site", "data", func(t *testing.T, base string) {
			mkdir(t, filepath.Join(base, "data"))
			write(t, filepath.Join(base, "data", "keep"))
		}, "data", `not empty: it holds "keep"`},
		{"it is a file", "etc/site", "data", func(t *testing.T, base string) {
			write(t, filepath.Join(base, "data"))
		}, "data", "not a directory"},
		{"it is a link to nothing", "etc/site", "data", func(t *testing.T, base string) {
			symlink(t, filepath.Join(base, "gone"), filepath.Join(base, "data"))
		}, "data", "link to nothing"},
		{"the directory above is missing", "etc/site", "spool/data", func(*testing.T, string) {},
			"spool", "filesystem may not be mounted"},
		{"it is the new site directory", "site", "site", func(*testing.T, string) {},
			"site", "is the site directory"},
		{"it is the empty site directory", "site", "link", func(t *testing.T, base string) {
			mkdir(t, filepath.Join(base, "site"))
			symlink(t, "site", filepath.Join(base, "link"))
		}, "link", "is the site directory"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			tc.prepare(t, base)
			before := tree(t, base)
			err := Init(filepath.Join(base, tc.site), filepath.Join(base, tc.storage), "", "")
			if err == nil || !strings.Contains(err.Error(), filepath.Join(base, tc.names)) || !strings.Contains(err.Error(), tc.reason) {
				t.Errorf("Init = %v; want an error with %s and %q", err, filepath.Join(base, tc.names), tc.reason)
			}
			if after := tree(t, base); !slices.Equal(after, before) {
				t.Errorf("after the refusal:\n%s\nbefore:\n%s", strings.Join(after, "\n"), strings.Join(before, "\n"))
			}
		})
	}
}

// When a step after the storage directory and its buffer fails, Init
// removes what it made, also the site directory, and nothing that was there
// before.
func TestInitRemovesWhatItMadeWhenItFails(t *testing.T) {
	for _, tc := range []struct {
		name          string
		site, storage string
		there         []string // the directories that are there before
	}{
		// A peers directory stops Init after it has made the buffer.
		{"empty storage directory", "site", "data", []string{"data", "site/peers"}},
		{"missing storage directory", "site", "data", []string{"site/peers"}},
		// Making the site makes the storage directory too, which stops Init
		// when it wants to make that one itself.
		{"missing site directory", "data/etc/site", "data", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			for _, dir := range tc.there {
				if err := os.MkdirAll(filepath.Join(base, dir), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			before := tree(t, base)
			if err := Init(filepath.Join(base, tc.site), filepath.Join(base, tc.storage), "", ""); err == nil {
				t.Fatal("Init succeeded")
			}
			if after := tree(t, base); !slices.Equal(after, before) {
				t.Errorf("after the failure:\n%s\nbefore:\n%s", strings.Join(after, "\n"), strings.Join(before, "\n"))
			}
		})
	}
}
