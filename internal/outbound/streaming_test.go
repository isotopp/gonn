package outbound_test

import (
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/counters"
)

// TestStreamingCorrelatesReorderedReplies checks the CHECK and TAKETHIS
// state machine: every CHECK of a batch goes out before any reply, replies
// in any order are matched by Message-ID, a TAKETHIS follows each 238 in
// reply order, and 438, 239 and 439 settle an article while 431 defers it
// for a retry on the same connection.
func TestStreamingCorrelatesReorderedReplies(t *testing.T) {
	t.Parallel()
	h := newHarness(t, harnessOptions{})
	const (
		accepted = "<accepted@example.net>"
		refused  = "<refused@example.net>"
		rejected = "<rejected@example.net>"
		deferred = "<deferred@example.net>"
	)
	for _, id := range []string{accepted, refused, rejected, deferred} {
		h.add(id)
	}
	h.peer.play(func(w *wire) error {
		if err := streamingCapabilities(w); err != nil {
			return err
		}
		for _, id := range []string{accepted, refused, rejected, deferred} {
			if err := w.expect("CHECK " + id); err != nil {
				return err
			}
		}
		if err := w.send("431 "+deferred, "238 "+rejected, "438 "+refused, "238 "+accepted); err != nil {
			return err
		}
		for _, id := range []string{rejected, accepted} {
			if err := w.expect("TAKETHIS " + id); err != nil {
				return err
			}
			if err := w.expectArticle(sentArticle(id)); err != nil {
				return err
			}
		}
		// Replies to TAKETHIS may also come out of order, and carry text.
		if err := w.send("239 "+accepted+" thanks", "439 "+rejected); err != nil {
			return err
		}
		// The deferred article is offered again once its retry is due.
		if err := w.expect("CHECK " + deferred); err != nil {
			return err
		}
		if err := w.send("238 " + deferred); err != nil {
			return err
		}
		if err := w.expect("TAKETHIS " + deferred); err != nil {
			return err
		}
		if err := w.expectArticle(sentArticle(deferred)); err != nil {
			return err
		}
		return w.send("239 " + deferred)
	})
	h.start()
	h.waitQueue(deferred)
	h.waitDeferred(1)
	h.wantCounts(1, 2, 1)
	h.wantRoundTrips(counters.CommandCHECK, 4)
	h.wantRoundTrips(counters.CommandTAKETHIS, 2)

	h.drainWithRetries() // The article may get its retry time only now.
	h.peer.wait(t, "streaming session")
	h.waitQueue()
	h.wantCounts(2, 2, 1)
	if got := h.peer.sessions.Load(); got != 1 {
		t.Fatalf("delivered over %d sessions, want 1", got)
	}
}

// TestStreamingUnexpectedReplyEndsSession checks that a reply the session
// cannot correlate or does not know ends the session without settling
// anything still in flight, and that the next session offers it again.
func TestStreamingUnexpectedReplyEndsSession(t *testing.T) {
	t.Parallel()
	const (
		awaiting = "<Awaiting@Example.NET>"
		other    = "<Other@Example.NET>"
	)
	for _, c := range []struct {
		name string
		// reply answers CHECK other and CHECK awaiting, TAKETHIS awaiting
		// having been sent after 238 awaiting.
		replies []string
		// sent is whether TAKETHIS awaiting is sent first.
		sent bool
		// queued is what stays queued after the session ends.
		queued []string
	}{
		// Changing the case of the ID's local part names another article.
		{"TAKETHIS reply for another ID", []string{"438 " + other, "239 " + strings.ToLower(awaiting)}, true, []string{awaiting}},
		{"CHECK reply for an unknown ID", []string{"238 <unknown@example.net>"}, false, []string{awaiting, other}},
		{"TAKETHIS reply to a CHECK", []string{"239 " + other}, false, []string{awaiting, other}},
		{"unknown reply code", []string{"400 Service unavailable"}, false, []string{awaiting, other}},
		{"malformed reply", []string{"23"}, false, []string{awaiting, other}},
		{"repeated CHECK reply", []string{"438 " + other, "438 " + other}, false, []string{awaiting}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, harnessOptions{})
			h.add(awaiting)
			h.add(other)
			h.peer.play(func(w *wire) error {
				if err := streamingCapabilities(w); err != nil {
					return err
				}
				for _, id := range []string{awaiting, other} {
					if err := w.expect("CHECK " + id); err != nil {
						return err
					}
				}
				if c.sent {
					if err := w.send("238 " + awaiting); err != nil {
						return err
					}
					if err := w.expect("TAKETHIS " + awaiting); err != nil {
						return err
					}
					if err := w.expectArticle(sentArticle(awaiting)); err != nil {
						return err
					}
				}
				if err := w.send(c.replies...); err != nil {
					return err
				}
				return nil
			}, func(w *wire) error {
				if err := streamingCapabilities(w); err != nil {
					return err
				}
				// Either may have broken the session, so each is offered alone.
				for _, id := range c.queued {
					if err := w.expect("CHECK " + id); err != nil {
						return err
					}
					if err := w.quiet(20 * time.Millisecond); err != nil {
						return err
					}
					if err := w.send("438 " + id); err != nil {
						return err
					}
				}
				return nil
			})
			h.start()
			h.peer.wait(t, "first session")
			h.peer.waitEnded(t, 1)
			h.waitQueue(c.queued...)
			h.redial(2)
			h.peer.wait(t, "retry session")
			h.waitQueue()
			if got := h.peer.sessions.Load(); got != 2 {
				t.Fatalf("delivered over %d sessions, want 2", got)
			}
		})
	}
}

// TestStreamingDroppedConnectionKeepsUnsettledArticles checks that a
// connection lost mid-pipeline settles only the articles whose final reply
// arrived: a refused CHECK is removed, while an article sent with TAKETHIS
// and one still awaiting its CHECK reply are offered again, one after the other.
func TestStreamingDroppedConnectionKeepsUnsettledArticles(t *testing.T) {
	t.Parallel()
	h := newHarness(t, harnessOptions{})
	const (
		sent     = "<sent@example.net>"
		refused  = "<refused@example.net>"
		awaiting = "<awaiting@example.net>"
	)
	for _, id := range []string{sent, refused, awaiting} {
		h.add(id)
	}
	h.peer.play(func(w *wire) error {
		if err := streamingCapabilities(w); err != nil {
			return err
		}
		for _, id := range []string{sent, refused, awaiting} {
			if err := w.expect("CHECK " + id); err != nil {
				return err
			}
		}
		if err := w.send("238 "+sent, "438 "+refused); err != nil {
			return err
		}
		if err := w.expect("TAKETHIS " + sent); err != nil {
			return err
		}
		if err := w.expectArticle(sentArticle(sent)); err != nil {
			return err
		}
		return w.conn.Close()
	}, func(w *wire) error {
		if err := streamingCapabilities(w); err != nil {
			return err
		}
		for _, id := range []string{sent, awaiting} {
			if err := w.expect("CHECK " + id); err != nil {
				return err
			}
			if err := w.send("438 " + id); err != nil {
				return err
			}
		}
		return nil
	})
	h.start()
	h.peer.wait(t, "dropped session")
	h.peer.waitEnded(t, 1)
	h.waitQueue(sent, awaiting)
	h.wantCounts(0, 1, 0)
	h.redial(2)
	h.peer.wait(t, "retry session")
	h.waitQueue()
	h.wantCounts(0, 3, 0)
}

// TestStreamingKeepsTheWindowOfChecks checks that no more CHECKs are
// outstanding than the stream window, and that each reply opens room for
// the next.
func TestStreamingKeepsTheWindowOfChecks(t *testing.T) {
	t.Parallel()
	h := newHarness(t, harnessOptions{window: 2, connections: 1})
	ids := []string{"<a@example.net>", "<b@example.net>", "<c@example.net>"}
	for _, id := range ids {
		h.add(id)
	}
	h.peer.play(func(w *wire) error {
		if err := streamingCapabilities(w); err != nil {
			return err
		}
		for _, id := range ids[:2] {
			if err := w.expect("CHECK " + id); err != nil {
				return err
			}
		}
		if err := w.quiet(200 * time.Millisecond); err != nil {
			return err
		}
		if err := w.send("438 " + ids[0]); err != nil {
			return err
		}
		if err := w.expect("CHECK " + ids[2]); err != nil {
			return err
		}
		return w.send("438 "+ids[2], "438 "+ids[1])
	})
	h.start()
	h.peer.wait(t, "windowed session")
	h.waitQueue()
}

// TestStreamingNegotiation checks how a session decides between streaming
// and IHAVE: by the capability list, or by MODE STREAM when CAPABILITIES
// is not available. A downstream that refuses both gets IHAVE.
func TestStreamingNegotiation(t *testing.T) {
	t.Parallel()
	const id = "<negotiated@example.net>"
	streams := func(w *wire) error {
		if err := w.expect("CHECK " + id); err != nil {
			return err
		}
		return w.send("438 " + id)
	}
	offers := func(w *wire) error {
		if err := w.expect("IHAVE " + id); err != nil {
			return err
		}
		return w.send("435 Duplicate")
	}
	for _, c := range []struct {
		name      string
		negotiate []string // CAPABILITIES reply, then MODE STREAM reply if any
		deliver   func(*wire) error
	}{
		{"capability STREAMING", []string{"101 Capabilities\r\nVERSION 2\r\nSTREAMING\r\n."}, streams},
		{"no capability STREAMING", []string{"101 Capabilities\r\nVERSION 2\r\nSTREAMINGX\r\n."}, offers},
		{"MODE STREAM permitted", []string{"500 Unknown command", "203 Streaming permitted"}, streams},
		{"MODE STREAM unknown", []string{"501 Syntax error", "500 Unknown command"}, offers},
		{"MODE STREAM refused", []string{"502 Not permitted", "502 Not permitted"}, offers},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, harnessOptions{})
			h.add(id)
			h.peer.play(func(w *wire) error {
				if err := w.expect("CAPABILITIES"); err != nil {
					return err
				}
				if err := w.send(c.negotiate[0]); err != nil {
					return err
				}
				if len(c.negotiate) > 1 {
					if err := w.expect("MODE STREAM"); err != nil {
						return err
					}
					if err := w.send(c.negotiate[1]); err != nil {
						return err
					}
				}
				return c.deliver(w)
			})
			h.start()
			h.peer.wait(t, "negotiated session")
			h.waitQueue()
			h.wantCounts(0, 1, 0)
		})
	}
}

// TestStreamingNegotiationFailureKeepsArticle checks that a downstream
// answering CAPABILITIES or MODE STREAM with an unexpected code gets no
// offer, and the article stays queued.
func TestStreamingNegotiationFailureKeepsArticle(t *testing.T) {
	t.Parallel()
	const id = "<kept@example.net>"
	for _, c := range []struct {
		name      string
		negotiate []string
	}{
		{"CAPABILITIES", []string{"480 Authentication required"}},
		{"MODE STREAM", []string{"500 Unknown command", "480 Authentication required"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, harnessOptions{})
			h.add(id)
			h.peer.play(func(w *wire) error {
				if err := w.expect("CAPABILITIES"); err != nil {
					return err
				}
				if err := w.send(c.negotiate[0]); err != nil {
					return err
				}
				if len(c.negotiate) > 1 {
					if err := w.expect("MODE STREAM"); err != nil {
						return err
					}
					if err := w.send(c.negotiate[1]); err != nil {
						return err
					}
				}
				return nil
			})
			h.start()
			h.peer.wait(t, "refused session")
			h.peer.waitEnded(t, 1)
			h.stop()
			if got := h.queuedIDs(); len(got) != 1 || got[0] != id {
				t.Fatalf("queue = %q, want %q", got, id)
			}
			h.wantCounts(0, 0, 0)
		})
	}
}
