package site

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/submission/submissiontest"
)

// mailSite is a site directory with a password and a CA file, and a
// configuration that uses them.
func mailSite(t *testing.T) (dir string, cfg Config) {
	t.Helper()
	dir = t.TempDir()
	for name, data := range map[string]string{"mail.password": "fixture secret\n", "ca.pem": string(submissiontest.CA())} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cfg = defaultConfig()
	cfg.Mail = MailSettings{Server: "mail.example.net", Username: "gonn", PasswordFile: "mail.password", From: "news@example.net"}
	return dir, cfg
}

func TestLoadMailReadsThePasswordAndTheAuthorities(t *testing.T) {
	t.Parallel()
	dir, cfg := mailSite(t)
	got, err := cfg.LoadMail(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Address != "mail.example.net:587" || got.Username != "gonn" || string(got.Password) != "fixture secret" ||
		got.From != "news@example.net" || got.Timeout != 30*time.Second || got.RootCAs != nil {
		t.Errorf("LoadMail = %+v", got)
	}
	cfg.Mail.Timeout, cfg.Mail.CAFile = 5*time.Second, "ca.pem"
	if got, err = cfg.LoadMail(dir); err != nil || got.Timeout != 5*time.Second || got.RootCAs == nil {
		t.Errorf("LoadMail with a time limit and a CA file = %+v, %v", got, err)
	}
	// Without a server the files are not needed yet, so the settings can be
	// made one by one.
	cfg.Mail = MailSettings{PasswordFile: "missing", CAFile: "missing"}
	if got, err = cfg.LoadMail(dir); err != nil || got.Enabled() {
		t.Errorf("LoadMail without a server = %+v, %v; want mail off", got, err)
	}
}

func TestLoadMailRefusesBadFiles(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		change func(dir string, cfg *Config) error
		want   string
	}{
		{"readable by others", func(dir string, _ *Config) error { return os.Chmod(filepath.Join(dir, "mail.password"), 0640) }, "the file of mail.password-file must be a private regular file"},
		{"readable by others with mail off", func(dir string, cfg *Config) error {
			cfg.Mail.Server = ""
			return os.Chmod(filepath.Join(dir, "mail.password"), 0604)
		}, "the file of mail.password-file must be a private regular file"},
		{"missing", func(dir string, _ *Config) error { return os.Remove(filepath.Join(dir, "mail.password")) }, "the file of mail.password-file is not there"},
		{"empty", func(dir string, _ *Config) error {
			return os.WriteFile(filepath.Join(dir, "mail.password"), []byte("\n"), 0600)
		}, "the file of mail.password-file cannot be used: password must be"},
		{"two lines", func(dir string, _ *Config) error {
			return os.WriteFile(filepath.Join(dir, "mail.password"), []byte("fixture secret\nmore\n"), 0600)
		}, "the file of mail.password-file cannot be used: password must be"},
		{"no certificate", func(dir string, cfg *Config) error { cfg.Mail.CAFile = "mail.password"; return nil }, "mail.password has no PEM certificate"},
		{"no CA file", func(dir string, cfg *Config) error { cfg.Mail.CAFile = "missing.pem"; return nil }, "missing.pem"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir, cfg := mailSite(t)
			if err := tc.change(dir, &cfg); err != nil {
				t.Fatal(err)
			}
			_, err := cfg.LoadMail(dir)
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "fixture secret") {
				t.Errorf("LoadMail = %v; want %q without the password", err, tc.want)
			}
		})
	}
}

// mail.server turns mail on, so it needs the settings without a default.
func TestAMailServerNeedsTheOtherSettings(t *testing.T) {
	t.Parallel()
	for key, remove := range map[string]func(*MailSettings){
		"mail.username":      func(m *MailSettings) { m.Username = "" },
		"mail.password-file": func(m *MailSettings) { m.PasswordFile = "" },
		"mail.from":          func(m *MailSettings) { m.From = "" },
	} {
		_, cfg := mailSite(t)
		if err := cfg.Validate(); err != nil {
			t.Fatal(err)
		}
		remove(&cfg.Mail)
		if err := cfg.Validate(); err == nil || err.Error() != key+" is required when mail.server is set" {
			t.Errorf("without %s: %v", key, err)
		}
		cfg.Mail.Server = ""
		if err := cfg.Validate(); err != nil {
			t.Errorf("without %s and mail.server: %v", key, err)
		}
	}
}

// An invalid value is refused by config set and in site.yaml, naming the
// key.
func TestInvalidMailSettingsAreRefused(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ key, value string }{
		{"mail.server", "mail.example.net:smtp"},
		{"mail.server", "smtp://mail.example.net"},
		{"mail.username", "a\x00b"},
		{"mail.from", "News <news@example.net>"},
		{"mail.from", "news"},
		{"mail.timeout", "soon"},
		{"mail.timeout", "-1s"},
	} {
		_, cfg := mailSite(t)
		if err := cfg.Set(tc.key, tc.value); err == nil || !strings.HasPrefix(err.Error(), tc.key+" must") {
			t.Errorf("Set(%s, %q) = %v; want it refused", tc.key, tc.value, err)
		}
	}
	for key, change := range map[string]func(*MailSettings){
		"mail.server":   func(m *MailSettings) { m.Server = "a b" },
		"mail.username": func(m *MailSettings) { m.Username = "a\x00b" },
		"mail.from":     func(m *MailSettings) { m.From = "news" },
		"mail.timeout":  func(m *MailSettings) { m.Timeout = -time.Second },
	} {
		_, cfg := mailSite(t)
		change(&cfg.Mail)
		if err := cfg.Validate(); err == nil || !strings.HasPrefix(err.Error(), key+" must") {
			t.Errorf("Validate with a bad %s = %v", key, err)
		}
	}
}
