package main

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/control"
)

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
