package site

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gonn/internal/controlkeys"
)

func TestControlProgram(t *testing.T) {
	for value, want := range map[string]string{
		"": "gpg1", "gpg1": "gpg1", "off": "", "gpg": "gpg",
		"/opt/gnupg/bin/gpg": "/opt/gnupg/bin/gpg", "bin/gpg": "/site/bin/gpg", "./off": "/site/off",
	} {
		if got := (ControlSettings{GPG: Text(value)}).Program("/site"); got != want {
			t.Errorf("controls.gpg %q: %q, want %q", value, got, want)
		}
	}
}

func TestAnInvalidControlProgramIsRefused(t *testing.T) {
	for _, value := range []string{"", " ", " gpg1", "gpg\x001", "gpg1\n"} {
		_, err := Effective(defaultConfig(), nil, lookupFrom(map[string]string{"GONN_CONTROLS_GPG": value}))
		if err == nil || !strings.HasPrefix(err.Error(), "GONN_CONTROLS_GPG must be") || !strings.Contains(err.Error(), "or off") {
			t.Errorf("GONN_CONTROLS_GPG=%q: %v", value, err)
		}
	}
	cfg := defaultConfig()
	cfg.Controls.GPG = " x"
	if err := cfg.Validate(); err == nil || !strings.HasPrefix(err.Error(), "controls.gpg must be") {
		t.Errorf("in site.yaml: %v", err)
	}
}

// A setting that site.yaml omits is shown with the default it runs with.
func TestTheSourceOfTheControlProgram(t *testing.T) {
	for _, origin := range SiteSources(defaultConfig(), nil, nil, nil) {
		if origin.Key == "controls.gpg" {
			if origin.Value != "gpg1" || origin.Source != FromDefault {
				t.Errorf("%+v", origin)
			}
			return
		}
	}
	t.Error("controls.gpg has no source")
}

func TestInitDoesNotReplaceControlKeys(t *testing.T) {
	for _, name := range []string{controlkeys.KeyringFile, controlkeys.SettingsFile} {
		dir := t.TempDir()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("mine"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := Init(dir, "", "", ""); err == nil || !strings.Contains(err.Error(), path+" is there already") {
			t.Errorf("Init over %s: %v", name, err)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != "mine" {
			t.Errorf("%s after Init: %q, %v", name, data, err)
		}
		assertEntries(t, dir, name)
	}
}
