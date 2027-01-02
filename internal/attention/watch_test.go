package attention

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/metrichistory"
)

// watched is a Watch of a healthy site whose sources are counted. Looking takes a
// second.
type watched struct {
	*Watch
	looks, reads int
	busy         sync.Mutex // Held while Look runs, as the daemon's mutex.
	change       func(*State)
	readErr      error
}

func watch(ctx context.Context, t *testing.T) *watched {
	w := &watched{}
	w.Watch = NewWatch(Sources{Context: ctx,
		Look: func(context.Context) State {
			w.busy.Lock()
			defer w.busy.Unlock()
			w.looks++
			time.Sleep(time.Second)
			state := healthy().State
			if w.change != nil {
				w.change(&state)
			}
			return state
		},
		Read: func(ctx context.Context, q metrichistory.Query) (metrichistory.Answer, error) {
			w.reads++
			if !w.busy.TryLock() {
				t.Error("the lock is held while the history is read")
			} else {
				w.busy.Unlock()
			}
			if len(q.Series) == 0 {
				t.Error("nothing is asked of the history")
			}
			return metrichistory.Answer{}, w.readErr
		}})
	return w
}

// However many ask, and whether at once or one after the other, gonn looks once in
// five seconds.
func TestAllShareOneLook(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w := watch(t.Context(), t)
		w.change = func(s *State) { s.Controls = w.looks }
		ask := func(want int) {
			t.Helper()
			var all sync.WaitGroup
			for range 50 {
				all.Go(func() {
					if list, err := w.List(t.Context()); err != nil || len(list.Items) != 1 {
						t.Errorf("%+v, %v", list, err)
					}
				})
			}
			all.Wait()
			if w.looks != want || w.reads != want {
				t.Fatalf("%d looks and %d reads; want %d", w.looks, w.reads, want)
			}
		}
		ask(1)
		time.Sleep(interval - time.Nanosecond)
		ask(1)
		time.Sleep(time.Nanosecond)
		ask(2)
	})
}

// A browser that goes away ends its own wait, and nobody else's.
func TestWhoAsksCanGoAway(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w := watch(t.Context(), t)
		first, leaveFirst := context.WithCancel(t.Context())
		second, leaveSecond := context.WithCancel(t.Context())
		var all sync.WaitGroup
		all.Go(func() { _, _ = w.List(first) })
		synctest.Wait()
		all.Go(func() {
			if _, err := w.List(second); !errors.Is(err, context.Canceled) {
				t.Errorf("who went away got %v", err)
			}
		})
		all.Go(func() {
			if _, err := w.List(t.Context()); err != nil {
				t.Errorf("who stayed got %v", err)
			}
		})
		synctest.Wait()
		leaveFirst()
		leaveSecond()
		all.Wait()
		if w.looks != 1 {
			t.Errorf("%d looks", w.looks)
		}
	})
}

// What fails is in the log once until it works again, with the error that the browser
// does not get. When gonn stops, everything fails, and nothing is logged. This test
// needs the log, so it runs alone.
func TestFailuresAreLoggedOnce(t *testing.T) {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(before)
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		w := watch(ctx, t)
		ask := func(item string, lines int) {
			t.Helper()
			list, err := w.List(t.Context())
			if err != nil || strings.Join(names(list), " ") != item {
				t.Fatalf("%q, %v; want %q", names(list), err, item)
			}
			if got := strings.Count(log.String(), "cannot tell all that needs attention"); got != lines {
				t.Fatalf("%d lines; want %d:\n%s", got, lines, log.String())
			}
			time.Sleep(interval)
		}
		w.readErr = errDisk
		ask(HistoryUnreadable, 1)
		ask(HistoryUnreadable, 1)
		w.readErr = nil
		ask("", 1)
		w.readErr = errDisk
		ask(HistoryUnreadable, 2)
		if !strings.Contains(log.String(), "input/output error") {
			t.Errorf("the log lacks the error:\n%s", log.String())
		}
		w.change = func(s *State) { s.ControlsErr = context.Canceled }
		stop()
		if _, err := w.List(t.Context()); !errors.Is(err, context.Canceled) || strings.Count(log.String(), "\n") != 2 {
			t.Errorf("gonn stops: %v\n%s", err, log.String())
		}
	})
}
