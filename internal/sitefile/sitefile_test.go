package sitefile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPathJoinsRelativeAndKeepsAbsoluteNames(t *testing.T) {
	site := filepath.Join(string(filepath.Separator), "srv", "news")
	absolute := filepath.Join(string(filepath.Separator), "etc", "gonn", "tls.crt")
	for name, want := range map[string]string{
		"site.yaml":                   filepath.Join(site, "site.yaml"),
		filepath.Join("tls", "a.crt"): filepath.Join(site, "tls", "a.crt"),
		filepath.Join("..", "shared"): filepath.Join(string(filepath.Separator), "srv", "shared"),
		absolute:                      absolute,
	} {
		if got := Path(site, name); got != want {
			t.Errorf("Path(%q, %q) = %q, want %q", site, name, got, want)
		}
	}
}

func TestReplaceFileReplacesContentWithoutLeavingTemporaries(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "site.yaml")
	if err := os.WriteFile(path, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceFile(path, []byte("new\n")); err != nil {
		t.Fatal(err)
	}
	assertContent(t, path, "new\n")
	assertOnlyEntries(t, dir, "site.yaml")
}

func TestReplaceYAMLWritesMarshalledValue(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "storage.yaml")
	value := struct {
		Name string `yaml:"name"`
		Size string `yaml:"size"`
	}{"default", "64 MiB"}
	if err := ReplaceYAML(path, value); err != nil {
		t.Fatal(err)
	}
	assertContent(t, path, "name: default\nsize: 64 MiB\n")
	assertOnlyEntries(t, dir, "storage.yaml")
}

func TestReplaceFileKeepsOldContentWhenStagingFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "site.yaml")
	if err := os.WriteFile(path, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A read-only directory refuses the temporary file.
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if err := ReplaceFile(path, []byte("new\n")); err == nil {
		t.Skip("directory permissions are not enforced for this user")
	}
	assertContent(t, path, "old\n")
	assertOnlyEntries(t, dir, "site.yaml")
}

func TestReplaceFileKeepsOldContentWhenPublishFails(t *testing.T) {
	dir := t.TempDir()
	// A directory at the destination makes the rename fail after staging.
	path := filepath.Join(dir, "site.yaml")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "keep"), []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceFile(path, []byte("new\n")); err == nil {
		t.Fatal("ReplaceFile over a non-empty directory succeeded")
	}
	assertContent(t, filepath.Join(path, "keep"), "old\n")
	assertOnlyEntries(t, dir, "site.yaml")
}

func TestStagedFileChangesNothingUntilPublished(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "effective.yaml")
	if err := os.WriteFile(path, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	staged, err := StageYAML(path, map[string]int{"window": 64})
	if err != nil {
		t.Fatal(err)
	}
	assertContent(t, path, "old\n")
	staged.Discard()
	assertContent(t, path, "old\n")
	assertOnlyEntries(t, dir, "effective.yaml")

	staged, err = stageFile(path, []byte("new\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := staged.Publish(); err != nil {
		t.Fatal(err)
	}
	staged.Discard()
	assertContent(t, path, "new\n")
	assertOnlyEntries(t, dir, "effective.yaml")
}

func assertContent(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("%s = %q, %v; want %q", path, got, err, want)
	}
}

func assertOnlyEntries(t *testing.T, dir string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, entry := range entries {
		got = append(got, entry.Name())
	}
	if len(got) != len(want) {
		t.Fatalf("%s holds %q, want %q", dir, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s holds %q, want %q", dir, got, want)
		}
	}
}

// The directory is synced after the rename, so a replaced file survives a
// power loss (S7 of the security review). The seam records each sync and
// what the destination held at that moment.
func TestPublishSyncsTheDirectoryAfterTheRename(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "site.yaml")
	if err := os.WriteFile(path, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	type sync struct{ dir, content string }
	var syncs []sync
	saved := syncDirectory
	t.Cleanup(func() { syncDirectory = saved })
	syncDirectory = func(name string) error {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		syncs = append(syncs, sync{name, string(data)})
		return saved(name)
	}

	if err := ReplaceFile(path, []byte("new\n")); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceYAML(path, map[string]int{"window": 64}); err != nil {
		t.Fatal(err)
	}
	staged, err := StageYAML(path, map[string]int{"window": 32})
	if err != nil {
		t.Fatal(err)
	}
	if len(syncs) != 2 {
		t.Fatalf("staging synced the directory: %v", syncs)
	}
	if err := staged.Publish(); err != nil {
		t.Fatal(err)
	}
	want := []sync{{dir, "new\n"}, {dir, "window: 64\n"}, {dir, "window: 32\n"}}
	if len(syncs) != len(want) {
		t.Fatalf("directory syncs %v; want %v", syncs, want)
	}
	for i := range want {
		if syncs[i] != want[i] {
			t.Errorf("sync %d: %v; want %v", i, syncs[i], want[i])
		}
	}
}

// A failed directory sync is returned: the file is in place, but it may
// not survive a crash, so the caller must not report success.
func TestPublishReturnsAFailedDirectorySync(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "site.yaml")
	saved := syncDirectory
	t.Cleanup(func() { syncDirectory = saved })
	injected := errors.New("injected directory sync failure")
	syncDirectory = func(string) error { return injected }
	err := ReplaceFile(path, []byte("new\n"))
	if !errors.Is(err, injected) || !errors.Is(err, ErrNotSynced) || !strings.Contains(err.Error(), dir) {
		t.Fatalf("ReplaceFile = %v; want the sync failure naming the directory", err)
	}
	assertOnlyEntries(t, dir, "site.yaml")
	if err := ReplaceFile(filepath.Join(dir, "missing", "site.yaml"), nil); err == nil || errors.Is(err, ErrNotSynced) {
		t.Errorf("a save that made no file = %v; it must not say that it did", err)
	}
}

func TestCheckPrivateRefusesFilesOthersMayRead(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "key.pem")
	if err := os.WriteFile(path, []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "live.pem")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []os.FileMode{0o600, 0o400, 0o700} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		if err := CheckPrivate(path); err != nil {
			t.Errorf("mode %v: %v", mode, err)
		}
		// A link is judged by the file it names, as for certbot's live
		// directory.
		if err := CheckPrivate(link); err != nil {
			t.Errorf("link to mode %v: %v", mode, err)
		}
	}
	for _, mode := range []os.FileMode{0o640, 0o604, 0o610, 0o601, 0o644} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{path, link} {
			if err := CheckPrivate(name); err == nil || err.Error() != name+" must be a private regular file" {
				t.Errorf("%s at mode %v: %v; want the refusal", name, mode, err)
			}
		}
	}
	if err := CheckPrivate(dir); err == nil || err.Error() != dir+" must be a private regular file" {
		t.Errorf("directory: %v; want the refusal", err)
	}
	if err := CheckPrivate(filepath.Join(dir, "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing file: %v; want not exist", err)
	}
}

// RemoveFile removes the file and then syncs its directory, so the file
// does not come back after a power loss; a missing file is no error.
func TestRemoveFileSyncsTheDirectory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "motd.txt")
	if err := os.WriteFile(path, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var syncs []string
	saved := syncDirectory
	t.Cleanup(func() { syncDirectory = saved })
	syncDirectory = func(name string) error {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("directory synced before the remove: %v", err)
		}
		syncs = append(syncs, name)
		return saved(name)
	}
	if err := RemoveFile(path); err != nil {
		t.Fatal(err)
	}
	if err := RemoveFile(path); err != nil {
		t.Fatalf("RemoveFile of a missing file: %v", err)
	}
	if len(syncs) != 1 || syncs[0] != dir {
		t.Fatalf("directory syncs %v; want one of %s", syncs, dir)
	}
	assertOnlyEntries(t, dir)
}

// CreateFile writes a new file and never overwrites one that is there.
func TestCreateFileNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "copy")
	if err := CreateFile(path, []byte("first\n")); err != nil {
		t.Fatal(err)
	}
	if err := CreateFile(path, []byte("second\n")); !errors.Is(err, os.ErrExist) {
		t.Fatalf("second CreateFile = %v; want it to match ErrExist", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "first\n" {
		t.Fatalf("file holds %q, %v; want the first", data, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("directory holds %v, %v; want only the file", entries, err)
	}
}
