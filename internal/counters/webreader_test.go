package counters_test

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/counters"
)

func TestWebReaderCountsCallsByResult(t *testing.T) {
	t.Parallel()
	var web counters.WebReader
	menu, marks := web.Call("menu"), web.Call("marks")
	if web.Call("menu") != menu {
		t.Error("Call made a second counter for a call")
	}
	menu.Record(counters.WebOK, 20*time.Millisecond)
	menu.Record(counters.WebOK, 20*time.Millisecond)
	menu.Record(counters.WebRefused, time.Microsecond)
	marks.Record(counters.WebFailed, time.Second)
	web.OverUser()
	web.OverSite()
	web.Began()

	got := web.Snapshot()
	if len(got.Calls) != 2 || got.Calls[0].Name != "menu" || got.Calls[1].Name != "marks" {
		t.Fatalf("calls: %+v", got.Calls)
	}
	if want := [4]int64{2, 1, 0, 0}; got.Calls[0].Requests != want {
		t.Errorf("menu: %v, want %v", got.Calls[0].Requests, want)
	}
	if want := [4]int64{0, 0, 1, 0}; got.Calls[1].Requests != want {
		t.Errorf("marks: %v, want %v", got.Calls[1].Requests, want)
	}
	// A refusal or a failure takes no usual time.
	if d := got.Calls[0].Duration; d.Count != 2 || d.Sum != 40*time.Millisecond || got.Calls[1].Duration.Count != 0 {
		t.Errorf("durations: %+v, %+v", d, got.Calls[1].Duration)
	}
	if got.OverUser != 1 || got.OverSite != 1 || got.Running != 1 {
		t.Errorf("snapshot: %+v", got)
	}
	web.Ended()
	if got := web.Snapshot().Running; got != 0 {
		t.Errorf("%d running", got)
	}
}

func TestWebReaderSessionsAreActiveForTenMinutes(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var web counters.WebReader
		expect := func(want int) {
			t.Helper()
			if got := web.Snapshot().Sessions; got != want {
				t.Errorf("%d active sessions, want %d", got, want)
			}
		}
		web.SessionUsed([32]byte{1})
		web.SessionUsed([32]byte{2})
		expect(2)
		time.Sleep(6 * time.Minute)
		web.SessionUsed([32]byte{2})
		expect(2)
		time.Sleep(6 * time.Minute)
		expect(1)
		time.Sleep(6 * time.Minute)
		expect(0)
	})
}
