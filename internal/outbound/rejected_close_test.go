package outbound_test

import "testing"

// A downstream that rejects an article and closes the connection has decided on
// that article alone: it is not sent again, and the others go over the next
// connection.
func TestARejectionBeforeACloseSettlesTheArticle(t *testing.T) {
	t.Parallel()
	const rejected, next = "<rejected@example.net>", "<next@example.net>"
	take := func(w *wire, id string) error {
		if err := w.expect("TAKETHIS " + id); err != nil {
			return err
		}
		return w.expectArticle(sentArticle(id))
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
	for name, scripts := range map[string][2]script{
		"TAKETHIS": {func(w *wire) error {
			if err := streamingCapabilities(w); err != nil {
				return err
			}
			for _, id := range []string{rejected, next} {
				if err := w.expect("CHECK " + id); err != nil {
					return err
				}
			}
			if err := w.send("238 "+rejected, "238 "+next); err != nil {
				return err
			}
			// The second is on its way when the connection ends.
			for _, id := range []string{rejected, next} {
				if err := take(w, id); err != nil {
					return err
				}
			}
			if err := w.send("439 " + rejected); err != nil {
				return err
			}
			return w.conn.Close()
		}, func(w *wire) error {
			if err := streamingCapabilities(w); err != nil {
				return err
			}
			if err := w.expect("CHECK " + next); err != nil {
				return err
			}
			if err := w.send("238 " + next); err != nil {
				return err
			}
			if err := take(w, next); err != nil {
				return err
			}
			return w.send("239 " + next)
		}},
		"IHAVE": {func(w *wire) error {
			if err := ihaveCapabilities(w); err != nil {
				return err
			}
			if err := transfer(w, rejected, "437 Rejected"); err != nil {
				return err
			}
			return w.conn.Close()
		}, func(w *wire) error {
			if err := ihaveCapabilities(w); err != nil {
				return err
			}
			return transfer(w, next, "235 Thanks")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, harnessOptions{})
			h.add(rejected)
			h.add(next)
			h.peer.play(scripts[0], scripts[1])
			h.start()
			h.peer.wait(t, "first session")
			h.drainWithRetries()
			h.peer.wait(t, "second session")
			h.waitQueue()
			h.wantCounts(1, 1, 0)
		})
	}
}
