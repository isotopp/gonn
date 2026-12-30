package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"gonn/internal/admission"
	"gonn/internal/control"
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
	s.askGnuPG(t.Context())
	s.retryControlChecks(t.Context())
	if s.checks.ready {
		t.Fatal("ready without a program")
	}
	script := "#!/bin/sh\ncase \"$*\" in *--version*) echo >>'" + asked + "';; esac\necho 'gpg (GnuPG) 1.4.23'\n"
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		s.retryControlChecks(t.Context())
		if !s.checks.ready {
			t.Fatalf("not ready: %s", s.checks.answer)
		}
	}
	if times, err := os.ReadFile(asked); err != nil || len(times) != 1 {
		t.Errorf("a program that works was asked %d times, %v; want once", len(times), err)
	}
}

// While GnuPG hangs, the daemon's mutex is free. The stop of the daemon ends
// the question, and the answer to one about older keys does not count.
func TestAHangingGnuPGHoldsUpNobody(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	keys, _, err := controlkeys.Set{}.InstallDefaults(dir)
	if err != nil {
		t.Fatal(err)
	}
	program, asked := filepath.Join(dir, "gpg1"), filepath.Join(dir, "asked")
	if err := os.WriteFile(program, []byte("#!/bin/sh\necho >>'"+asked+"'\nexec sleep 60\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	s := &daemon{site: dir, controlKeys: keys, admission: admission.New(admission.Options{Site: dir}),
		cfg: site.Config{Controls: site.ControlSettings{GPG: site.Text(program)}}}
	s.renewControlChecks()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	began := time.Now()
	go func() { s.askGnuPG(ctx); close(done) }()
	for {
		if _, err := os.Stat(asked); err == nil {
			break
		}
		if time.Since(began) > 10*time.Second {
			t.Fatal("the program does not run")
		}
		time.Sleep(time.Millisecond)
	}
	if !s.mu.TryLock() {
		t.Fatal("the mutex is held while the program runs")
	}
	s.controlKeys = controlkeys.Set{}
	s.renewControlChecks()
	s.mu.Unlock()
	cancel()
	<-done
	if took := time.Since(began); took >= controlCheckLimit {
		t.Errorf("the question ended after %s", took)
	}
	if s.checks.answer != "" || !s.checks.due {
		t.Errorf("checks %+v", s.checks)
	}
	s.askGnuPG(t.Context())
	if s.checks.answer != "no key is switched on" {
		t.Errorf("answer %q", s.checks.answer)
	}
}

// A command that needs nothing of the daemon's state does not wait for its
// mutex, also not on its way out.
func TestCommandsWithoutTheMutexDoNotWaitForIt(t *testing.T) {
	t.Parallel()
	s := &daemon{admission: admission.New(admission.Options{Site: t.TempDir()})}
	s.mu.Lock()
	defer s.mu.Unlock()
	done := make(chan error, 1)
	go func() {
		_, err := s.handle(t.Context(), control.ByCommand, control.Request{Action: "controlmsg.checkgroups"})
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("no error without a Message-ID")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("it waits")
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
