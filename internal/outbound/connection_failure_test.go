package outbound_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

// A downstream that closes every connection is logged once, however often
// delivery retries, and once more when a connection works again.
func TestFailedConnectionsAreLogged(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	h := newHarness(t, harnessOptions{})
	const id = "<logged@example.net>"
	h.add(id)
	h.start()
	h.redial(3) // No script: each session is closed at once.
	h.peer.play(func(w *wire) error {
		if err := ihaveCapabilities(w); err != nil {
			return err
		}
		if err := w.expect("IHAVE " + id); err != nil {
			return err
		}
		return w.send("435 Duplicate")
	})
	h.redial(4)
	h.waitQueue()
	h.stop() // Delivery no longer writes to buf.

	failed := strings.Count(buf.String(), "level=WARN msg=\"outbound connection failed\" peer="+fakePeer)
	restored := strings.Count(buf.String(), "level=INFO msg=\"outbound connection restored\" peer="+fakePeer)
	// The close is a reset or an end of file, so a second failure can count
	// as another one, but not within a minute of the test's clock.
	if failed != 1 || restored != 1 {
		t.Fatalf("logged %d failures and %d restored, want 1 and 1:\n%s", failed, restored, buf.String())
	}
}
