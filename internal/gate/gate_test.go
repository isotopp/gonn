package gate_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/gate"
)

func never() error { return nil }

func enter(t *testing.T, g *gate.Gate) (leave func()) {
	t.Helper()
	leave, _ = g.TryEnter()
	if leave == nil {
		t.Fatal("the gate is shut")
	}
	return leave
}

// The gate is never open for a moment under this load, so a caller that only
// tries would wait for ever.
func TestShutUnderSteadyLoad(t *testing.T) {
	t.Parallel()
	var g gate.Gate
	var inside, entered atomic.Int64
	ctx, cancel := context.WithCancel(t.Context())
	var users sync.WaitGroup
	for range 16 {
		users.Go(func() {
			for {
				leave, err := g.Enter(ctx)
				if err != nil {
					return
				}
				inside.Add(1)
				entered.Add(1)
				time.Sleep(time.Millisecond)
				inside.Add(-1)
				leave()
			}
		})
	}
	for range 50 {
		for before := entered.Load(); entered.Load() < before+16; {
			time.Sleep(100 * time.Microsecond)
		}
		open, err := g.Shut(t.Context(), never)
		if err != nil {
			t.Fatal(err)
		}
		if n := inside.Load(); n != 0 {
			t.Fatalf("%d users are inside the shut gate", n)
		}
		open()
	}
	cancel()
	users.Wait()
}

func TestShutGivesUp(t *testing.T) {
	t.Parallel()
	var g gate.Gate
	leave := enter(t, &g)
	full := errors.New("full")
	if _, err := g.Shut(t.Context(), func() error { return full }); !errors.Is(err, full) {
		t.Fatalf("Shut = %v; want why it waits in vain", err)
	}
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := g.Shut(ended, never); !errors.Is(err, context.Canceled) {
		t.Fatalf("Shut = %v; want the error of the context", err)
	}
	// The gate is open again, and can be shut once the user has left.
	enter(t, &g)()
	leave()
	open, ok := g.TryShut()
	if !ok {
		t.Fatal("an empty gate cannot be shut")
	}
	if _, err := g.Shut(t.Context(), func() error { return full }); !errors.Is(err, full) {
		t.Fatalf("a second Shut = %v; want why it waits in vain", err)
	}
	if _, err := g.Enter(ended); !errors.Is(err, context.Canceled) {
		t.Fatalf("Enter = %v; want the error of the context", err)
	}
	open()
	enter(t, &g)()
}

// Callers of Shut follow each other, and each is alone.
func TestOneShutsAtATime(t *testing.T) {
	t.Parallel()
	var g gate.Gate
	var alone atomic.Int64
	var callers sync.WaitGroup
	for range 8 {
		callers.Go(func() {
			for range 200 {
				open, err := g.Shut(t.Context(), never)
				if err != nil {
					t.Error(err)
					return
				}
				if alone.Add(1) != 1 {
					t.Error("two callers have shut the gate")
				}
				alone.Add(-1)
				open()
				if leave, err := g.Enter(t.Context()); err == nil {
					leave()
				}
			}
		})
	}
	callers.Wait()
}
