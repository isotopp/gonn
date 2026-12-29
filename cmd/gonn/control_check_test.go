package main

import (
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"gonn/internal/admission"
	"gonn/internal/controlkeys"
	"gonn/internal/site"
)

// A GnuPG that did not answer once, or was installed later, is found without a
// reload.
func TestAskGnuPGAgainUntilItWorks(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	keys, _, err := controlkeys.Set{}.InstallDefaults(dir)
	if err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(dir, "gpg1")
	asked := filepath.Join(dir, "asked")
	s := &daemon{site: dir, controlKeys: keys, admission: admission.New(admission.Options{Site: dir}),
		cfg: site.Config{Controls: site.ControlSettings{GPG: site.Text(program)}}}
	s.renewControlChecks()
	s.retryControlChecks()
	if s.controlChecksReady {
		t.Fatal("ready without a program")
	}
	script := "#!/bin/sh\necho >>'" + asked + "'\necho 'gpg (GnuPG) 1.4.23'\n"
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		s.retryControlChecks()
		if !s.controlChecksReady {
			t.Fatalf("not ready: %s", s.controlCheckAnswer)
		}
	}
	if times, err := os.ReadFile(asked); err != nil || len(times) != 1 {
		t.Errorf("a program that works was asked %d times, %v; want once", len(times), err)
	}
}

func TestEvery(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		stop := every(t.Context(), time.Minute, func() { calls++ })
		time.Sleep(3*time.Minute + time.Second)
		stop()
		time.Sleep(time.Hour)
		if calls != 3 {
			t.Errorf("%d calls, want 3", calls)
		}
	})
}
