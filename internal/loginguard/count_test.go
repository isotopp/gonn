package loginguard_test

import (
	"net/netip"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/loginguard"
)

func TestLoginsThatFindNoPlaceAreLoggedOnceAMinute(t *testing.T) {
	buf := captureLog(t)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	c := loginguard.New(loginguard.Options{}, func() time.Time { return now }, nil)
	first, second := netip.MustParseAddr("::ffff:192.0.2.7"), netip.MustParseAddr("2001:db8::1")
	expect := func(when, want string) {
		t.Helper()
		if buf.String() != want {
			t.Errorf("%s:\n%swant:\n%s", when, buf, want)
		}
		buf.Reset()
	}
	c.Count(loginguard.WebReader, loginguard.Busy, first)
	c.Count(loginguard.Transit, loginguard.Busy, first)
	c.Count(loginguard.WebReader, loginguard.Failed, first)
	expect("at once", `level=WARN msg="logins find no free place" service=web_reader count=1 addr=192.0.2.7`+"\n"+
		`level=WARN msg="logins find no free place" service=transit count=1 addr=192.0.2.7`+"\n")
	for range 1000 {
		c.Count(loginguard.WebReader, loginguard.Busy, second)
	}
	c.Sweep()
	expect("within the minute", "")
	now = now.Add(time.Minute)
	c.Sweep()
	expect("after it", `level=WARN msg="logins find no free place" service=web_reader count=1000 addr=2001:db8::1`+"\n")
	now = now.Add(time.Hour)
	c.Sweep()
	expect("without more", "")

	want := loginguard.Stats{}
	want.Logins[loginguard.WebReader][loginguard.Busy] = 1001
	want.Logins[loginguard.WebReader][loginguard.Failed] = 1
	want.Logins[loginguard.Transit][loginguard.Busy] = 1
	if got := c.Stats(); got != want {
		t.Errorf("counted %v; want %v", got, want)
	}
}

func TestLockedAddressesAreCounted(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	c := loginguard.New(loginguard.Options{LockoutAfter: 2, Lockout: time.Minute}, func() time.Time { return now }, nil)
	for i, addr := range []string{"192.0.2.1", "192.0.2.2", "192.0.2.2", "2001:db8::1", "2001:db8::2"} {
		c.Fail(netip.MustParseAddr(addr), loginguard.Reader(string(rune('a'+i))))
	}
	if got := c.Stats().Locked; got != 2 {
		t.Errorf("%d addresses are locked out; want 2, as an IPv6 network is one", got)
	}
	now = now.Add(time.Minute) // The end counts also before Sweep.
	if got := c.Stats().Locked; got != 0 {
		t.Errorf("%d addresses are locked out after the time", got)
	}
}
