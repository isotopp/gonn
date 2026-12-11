package sitefile

import (
	"os"
	"path/filepath"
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

	staged, err = StageFile(path, []byte("new\n"))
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
