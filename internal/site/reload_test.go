package site

import (
	"slices"
	"testing"
)

// effectiveSite reads content as site.yaml and puts env over it, as the
// daemon does at start and on reload.
func effectiveSite(t *testing.T, content string, env Lookup) Config {
	t.Helper()
	file, err := Read(writeSite(t, minimalSite+content))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Effective(file, nil, env)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// A reload applies the reloadable settings and keeps the running value
// of each restart-only one, naming those whose value site.yaml changes
// (T-08 of the operator-interface epic). A different text for the same
// value, or a key added at the value in use, is no change.
func TestAReloadKeepsTheRunningValueOfEachRestartOnlySetting(t *testing.T) {
	running := effectiveSite(t, "sync: {interval: 3s}\nconcurrency: {threads: 4}\n", nil)
	next := effectiveSite(t, "sync: {interval: 5s, bytes: 16MiB}\nconcurrency: {threads: 4}\n"+
		"articles: {max-bytes: 200000}\nlogin: {window: 600s}\n", nil)
	cfg, kept, err := KeepRestartOnly(running, next)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"sync.interval", "sync.bytes"}; !slices.Equal(kept, want) {
		t.Errorf("kept = %v; want %v", kept, want)
	}
	if cfg.Sync.Interval != "3s" || cfg.Sync.Bytes != "" || cfg.Login.Window != "" || cfg.Concurrency.Threads != "4" {
		t.Errorf("restart-only settings = %+v, %+v, %+v; want the running ones", cfg.Sync, cfg.Login, cfg.Concurrency)
	}
	if cfg.Articles.MaxBytes != 200000 {
		t.Errorf("articles.max-bytes = %d; want the reloaded 200000", cfg.Articles.MaxBytes)
	}
}

// Taking a restart-only key out of site.yaml changes its value back to
// the default, so the reload names it too.
func TestARemovedRestartOnlyKeyIsKeptAndNamed(t *testing.T) {
	running := effectiveSite(t, "sync: {interval: 3s}\n", nil)
	next := effectiveSite(t, "", nil)
	cfg, kept, err := KeepRestartOnly(running, next)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"sync.interval"}; !slices.Equal(kept, want) || cfg.Sync.Interval != "3s" {
		t.Errorf("kept = %v, sync.interval = %q; want %v and 3s", kept, cfg.Sync.Interval, want)
	}
}

// A restart-only setting that a variable gives is not named when only
// site.yaml changes it, since the variable still wins.
func TestARestartOnlyChangeMaskedByAVariableIsNotNamed(t *testing.T) {
	env := lookupFrom(map[string]string{"GONN_SYNC_INTERVAL": "4s"})
	running := effectiveSite(t, "sync: {interval: 3s}\n", env)
	next := effectiveSite(t, "sync: {interval: 5s}\n", env)
	cfg, kept, err := KeepRestartOnly(running, next)
	if err != nil {
		t.Fatal(err)
	}
	if len(kept) != 0 || cfg.Sync.Interval != "4s" {
		t.Errorf("kept = %v, sync.interval = %q; want none and 4s", kept, cfg.Sync.Interval)
	}
}
