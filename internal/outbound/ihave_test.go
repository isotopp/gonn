package outbound_test

import (
	"testing"

	"github.com/isotopp/gonn/internal/counters"
)

// TestIHAVESettlesOnlyTerminalReplies checks the IHAVE state machine on one
// connection: 435 refuses without a transfer, 335 sends the article, 235
// accepts it and 437 rejects it; those settle the article. 436, to the
// offer or to the transfer, defers it for a retry on the same connection.
func TestIHAVESettlesOnlyTerminalReplies(t *testing.T) {
	t.Parallel()
	h := newHarness(t, harnessOptions{})
	const (
		accepted      = "<accepted@example.net>"
		refused       = "<refused@example.net>"
		rejected      = "<rejected@example.net>"
		deferred      = "<deferred@example.net>"
		deferredLater = "<deferred-after-transfer@example.net>"
	)
	for _, id := range []string{accepted, refused, rejected, deferred, deferredLater} {
		h.add(id)
	}
	transfer := func(w *wire, id, reply string) error {
		if err := w.expect("IHAVE " + id); err != nil {
			return err
		}
		if err := w.send("335 Send it"); err != nil {
			return err
		}
		if err := w.expectArticle(sentArticle(id)); err != nil {
			return err
		}
		return w.send(reply)
	}
	refuse := func(w *wire, id, reply string) error {
		if err := w.expect("IHAVE " + id); err != nil {
			return err
		}
		return w.send(reply)
	}
	h.peer.play(func(w *wire) error {
		if err := ihaveCapabilities(w); err != nil {
			return err
		}
		for _, step := range []struct {
			offer      func(*wire, string, string) error
			id, answer string
		}{
			{transfer, accepted, "235 Thanks"},
			{refuse, refused, "435 Duplicate"},
			{transfer, rejected, "437 Rejected"},
			{refuse, deferred, "436 Try later"},
			{transfer, deferredLater, "436 Try later"},
			// The retry offers only the deferred articles.
			{transfer, deferred, "235 Thanks"},
			{refuse, deferredLater, "435 Duplicate"},
		} {
			if err := step.offer(w, step.id, step.answer); err != nil {
				return err
			}
		}
		return nil
	})
	h.start()
	h.waitQueue(deferred, deferredLater)
	h.waitDeferred(2)
	h.wantCounts(1, 2, 2)
	h.wantRoundTrips(counters.CommandIHAVE, 5)

	h.drainWithRetries() // The article may get its retry time only now.
	h.peer.wait(t, "IHAVE session")
	h.waitQueue()
	h.wantCounts(2, 3, 2)
	if got := h.peer.sessions.Load(); got != 1 {
		t.Fatalf("delivered over %d sessions, want 1", got)
	}
}

// TestIHAVEUnexpectedReplyKeepsArticle checks that an unknown reply to an
// offer or a transfer, or a connection lost before the final reply, ends
// the session without settling the article, and that a new session offers
// it again.
func TestIHAVEUnexpectedReplyKeepsArticle(t *testing.T) {
	t.Parallel()
	const id = "<kept@example.net>"
	for _, c := range []struct {
		name string
		// transfer sends 335 and reads the article before reply.
		transfer bool
		reply    []string // none: the downstream closes the connection
	}{
		{"offer reply 400", false, []string{"400 Going away"}},
		{"offer reply 238", false, []string{"238 " + id}},
		{"malformed offer reply", false, []string{"33"}},
		{"transfer reply 335", true, []string{"335 Send it"}},
		{"transfer reply 400", true, []string{"400 Going away"}},
		{"dropped before the offer reply", false, nil},
		{"dropped before the transfer reply", true, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, harnessOptions{})
			h.add(id)
			h.peer.play(func(w *wire) error {
				if err := ihaveCapabilities(w); err != nil {
					return err
				}
				if err := w.expect("IHAVE " + id); err != nil {
					return err
				}
				if c.transfer {
					if err := w.send("335 Send it"); err != nil {
						return err
					}
					if err := w.expectArticle(sentArticle(id)); err != nil {
						return err
					}
				}
				if c.reply == nil {
					return w.conn.Close()
				}
				return w.send(c.reply...)
			}, func(w *wire) error {
				if err := ihaveCapabilities(w); err != nil {
					return err
				}
				if err := w.expect("IHAVE " + id); err != nil {
					return err
				}
				return w.send("435 Duplicate")
			})
			h.start()
			h.peer.wait(t, "first session")
			h.peer.waitEnded(t, 1)
			if got := h.queuedIDs(); len(got) != 1 || got[0] != id {
				t.Fatalf("queue after the first session = %q, want %q", got, id)
			}
			h.wantCounts(0, 0, 0)
			h.redial(2)
			h.peer.wait(t, "retry session")
			h.waitQueue()
			h.wantCounts(0, 1, 0)
		})
	}
}
