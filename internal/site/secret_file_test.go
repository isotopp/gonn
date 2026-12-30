package site

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Somebody may put the secret itself where the name of its file belongs. The errors about
// that file reach the browser and the journal, so they name the setting, and neither the
// value nor the path.
func TestErrorsAboutASecretFileNameOnlyTheSetting(t *testing.T) {
	t.Parallel()
	const value = "hunter2"
	load := map[string]func(Config, string) error{
		"mail.password-file": func(cfg Config, dir string) error { _, err := cfg.LoadMail(dir); return err },
		"metrics.token-file": func(cfg Config, dir string) error { return cfg.CheckTokenFile(dir) },
	}
	put := func(path, text string, mode os.FileMode) {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	states := []struct {
		name  string
		make  func(path string)
		value string
		want  string
		only  string // The setting that minds, or empty for all.
	}{
		{"missing", func(string) {}, value, "is not there", "mail.password-file"},
		{"readable by others", func(path string) { put(path, "x\n", 0o644) }, value, "must be a private regular file", ""},
		{"a directory", func(path string) { _ = os.Mkdir(path, 0o700) }, value, "must be a private regular file", ""},
		{"empty", func(path string) { put(path, "\n", 0o600) }, value, "password must be", "mail.password-file"},
		{"below a file", func(path string) { put(filepath.Dir(path), "", 0o600) }, value + "/" + value, "not a directory", ""},
		{"longer than a name can be", func(string) {}, strings.Repeat(value, 50), "file name too long", ""},
	}
	for _, setting := range settingsTable {
		if !setting.Secret {
			continue
		}
		loadFile := load[setting.Key]
		if loadFile == nil {
			t.Errorf("this test does not know how to load the file of %s", setting.Key)
			continue
		}
		for _, state := range states {
			if !slices.Contains([]string{"", setting.Key}, state.only) {
				continue
			}
			dir, cfg := mailSite(t)
			*setting.place(&cfg).(*string) = state.value
			state.make(filepath.Join(dir, state.value))
			err := loadFile(cfg, dir)
			if err == nil || !strings.Contains(err.Error(), setting.Key) || !strings.Contains(err.Error(), state.want) ||
				strings.Contains(err.Error(), value) || strings.Contains(err.Error(), dir) {
				t.Errorf("%s, %s: %v", setting.Key, state.name, err)
			}
		}
	}
}
