package loginguard_test

import (
	"bytes"
	"log/slog"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/loginguard"
)

// captureLog sends the default logger to a buffer for the test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		},
	})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &buf
}

func TestLogFailureQuotesTheNameAndCutsItTo64Bytes(t *testing.T) {
	buf := captureLog(t)
	addr := netip.MustParseAddr("::ffff:192.0.2.7")
	loginguard.LogFailure("reader", "plain-name", addr, 563)
	loginguard.LogFailure("management", "a\"b\nlevel=ERROR "+strings.Repeat("x", 80), addr, 563)
	// 63 ASCII bytes and a two-byte rune: the cut keeps the rune whole by
	// dropping it.
	loginguard.LogFailure("transit", strings.Repeat("y", 63)+"é", addr, 563)
	// A name of the most bytes stays whole. One that has no start of a rune in its
	// first 65 bytes leaves nothing to show.
	loginguard.LogFailure("web", strings.Repeat("z", 64), addr, 563)
	loginguard.LogFailure("web", strings.Repeat("\x80", 65), addr, 563)
	loginguard.LogFailure("reader", "six", netip.MustParseAddr("2001:db8::7"), 119)
	loginguard.LogFailure("reader", "no-port", addr, 0)

	want := strings.Join([]string{
		`level=WARN msg="login failed" service=reader user=plain-name addr=192.0.2.7:563`,
		`level=WARN msg="login failed" service=management user="a\"b\nlevel=ERROR ` + strings.Repeat("x", 48) + `" addr=192.0.2.7:563`,
		`level=WARN msg="login failed" service=transit user=` + strings.Repeat("y", 63) + ` addr=192.0.2.7:563`,
		`level=WARN msg="login failed" service=web user=` + strings.Repeat("z", 64) + ` addr=192.0.2.7:563`,
		`level=WARN msg="login failed" service=web user="" addr=192.0.2.7:563`,
		`level=WARN msg="login failed" service=reader user=six addr=[2001:db8::7]:119`,
		`level=WARN msg="login failed" service=reader user=no-port addr=192.0.2.7`,
	}, "\n") + "\n"
	if buf.String() != want {
		t.Fatalf("log:\n%s\nwant:\n%s", buf.String(), want)
	}
}

func TestLogEventLogsLockoutStartAndEnd(t *testing.T) {
	buf := captureLog(t)
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	loginguard.LogEvent(loginguard.Event{Address: "2001:db8::/64", Locked: true, At: at, Until: at.Add(15 * time.Minute)})
	loginguard.LogEvent(loginguard.Event{Address: "2001:db8::/64", Locked: true, At: at, Refused: 1000})
	loginguard.LogEvent(loginguard.Event{Address: "2001:db8::/64", Locked: false, At: at.Add(15 * time.Minute)})
	want := `level=WARN msg="login lockout started" addr=2001:db8::/64 until=2026-12-14T12:15:00.000Z` + "\n" +
		`level=WARN msg="login lockout refused attempts" addr=2001:db8::/64 count=1000` + "\n" +
		`level=INFO msg="login lockout ended" addr=2001:db8::/64` + "\n"
	if buf.String() != want {
		t.Fatalf("log:\n%s\nwant:\n%s", buf.String(), want)
	}
}

func TestOptionsAreTheThresholdsInUse(t *testing.T) {
	for _, test := range []struct{ given, want loginguard.Options }{
		{loginguard.Options{Lockout: time.Minute}, loginguard.Options{Window: 10 * time.Minute, DelayAfter: 5, MaxDelay: 30 * time.Second, Lockout: time.Minute}},
		{loginguard.Options{LockoutAfter: 3}, loginguard.Options{Window: 10 * time.Minute, DelayAfter: 5, MaxDelay: 30 * time.Second, LockoutAfter: 3, Lockout: 15 * time.Minute}},
	} {
		if got := loginguard.New(test.given, nil, nil).Options(); got != test.want {
			t.Errorf("Options() for %+v = %+v; want %+v", test.given, got, test.want)
		}
	}
}
