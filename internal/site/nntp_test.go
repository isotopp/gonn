package site

import (
	"strings"
	"testing"
)

// One listener pair serves peers and readers: the nntp keys have the
// defaults of the old reader listeners, and nntp.enabled is on.
func TestTheNNTPListenerKeys(t *testing.T) {
	for _, want := range []struct{ key, env, dflt, description string }{
		{"nntp.enabled", "GONN_NNTP_ENABLED", "true", "peers and readers"},
		{"nntp.implicit-tls", "GONN_NNTP_IMPLICIT_TLS", "127.0.0.1:1563", "implicit TLS"},
		{"nntp.starttls", "GONN_NNTP_STARTTLS", "127.0.0.1:1119", "STARTTLS"},
		{"reader.enabled", "GONN_READER_ENABLED", "false", "MODE READER"},
		{"concurrency.max-sessions", "GONN_MAX_SESSIONS", "256", "Concurrent NNTP sessions"},
	} {
		setting, ok := lookupSetting(want.key)
		if !ok {
			t.Errorf("%s is not in the table", want.key)
			continue
		}
		if setting.Env != want.env || setting.Default != want.dflt {
			t.Errorf("%s has %s and default %q; want %s and %q", want.key, setting.Env, setting.Default, want.env, want.dflt)
		}
		if !strings.Contains(setting.Description, want.description) || strings.Contains(setting.Description, "per service") {
			t.Errorf("%s is described as %q; want it to mention %q, and no service", want.key, setting.Description, want.description)
		}
	}
	if setting, _ := lookupSetting("login.max-sessions-per-address"); strings.Contains(setting.Description, "service") {
		t.Errorf("login.max-sessions-per-address is described per service: %q", setting.Description)
	}
	cfg := defaultConfig()
	if cfg.NNTP != (NNTPSettings{Enabled: true, Implicit: "127.0.0.1:1563", StartTLS: "127.0.0.1:1119"}) || cfg.Reader.Enabled {
		t.Errorf("a new site has the listeners %+v and reader.enabled %v; want the defaults and readers off", cfg.NNTP, cfg.Reader.Enabled)
	}
	if limit := (Runtime{}).SessionLimit(); limit != 256 {
		t.Errorf("the default session limit is %d; want 256", limit)
	}
}

// The listener keys of the transit and reader services are gone, and each
// names the key that replaces it.
var replacedKeys = map[string]string{
	"transit.enabled":      "nntp.enabled",
	"transit.implicit-tls": "nntp.implicit-tls",
	"transit.starttls":     "nntp.starttls",
	"reader.implicit-tls":  "nntp.implicit-tls",
	"reader.starttls":      "nntp.starttls",
}

func TestASiteYAMLWithARemovedKeyIsRefused(t *testing.T) {
	for old, replacement := range replacedKeys {
		section, name, _ := strings.Cut(old, ".")
		line := "    " + name + ": " + map[bool]string{true: "true", false: "127.0.0.1:1564"}[name == "enabled"] + "\n"
		dir := writeRuntimeSite(t, line, "", "")
		if section == "reader" {
			dir = writeRuntimeSite(t, "", "", "reader:\n"+line)
		}
		_, err := Read(dir)
		if err == nil || !strings.Contains(err.Error(), old) || !strings.Contains(err.Error(), replacement) {
			t.Errorf("site.yaml with %s: %v; want it refused, naming %s", old, err, replacement)
		}
	}
}

func TestSetRefusesARemovedKeyNamingItsReplacement(t *testing.T) {
	for old, replacement := range replacedKeys {
		cfg := defaultConfig()
		err := cfg.Set(old, "127.0.0.1:2119")
		if err == nil || !strings.Contains(err.Error(), old) || !strings.Contains(err.Error(), replacement) {
			t.Errorf("Set(%s) = %v; want it refused, naming %s", old, err, replacement)
		}
	}
}
