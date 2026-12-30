package loginguard_test

import (
	"bytes"
	"log/slog"
	"net/netip"
	"strings"
	"testing"
	"time"

	"gonn/internal/loginguard"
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
	loginguard.LogFailure("reader", "plain-name", addr)
	loginguard.LogFailure("management", "a\"b\nlevel=ERROR "+strings.Repeat("x", 80), addr)
	// 63 ASCII bytes and a two-byte rune: the cut keeps the rune whole by
	// dropping it.
	loginguard.LogFailure("transit", strings.Repeat("y", 63)+"é", addr)

	want := strings.Join([]string{
		`level=WARN msg="login failed" service=reader user=plain-name addr=192.0.2.7`,
		`level=WARN msg="login failed" service=management user="a\"b\nlevel=ERROR ` + strings.Repeat("x", 48) + `" addr=192.0.2.7`,
		`level=WARN msg="login failed" service=transit user=` + strings.Repeat("y", 63) + ` addr=192.0.2.7`,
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
	c := loginguard.New(loginguard.Options{Lockout: time.Minute}, nil, nil)
	got := c.Options()
	want := loginguard.DefaultOptions()
	want.Lockout = time.Minute
	want.LockoutAfter = 0
	if got != want {
		t.Fatalf("Options() = %+v; want %+v", got, want)
	}
}
