package outbound_test

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/peerqueue"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/spool"
)

// New articles that arrive while a backlog of several segments goes out do not
// wait for it, and of the backlog the newest segments go first (US-02).
func TestNewArticlesGoBeforeABacklog(t *testing.T) {
	for _, connections := range []peers.Connections{1, 4} {
		t.Run(fmt.Sprint(connections), func(t *testing.T) {
			bothModes(t, func(t *testing.T, streams bool) {
				h := newHarness(t, harnessOptions{connections: connections, queue: peerqueue.Options{SegmentSize: 40_000}})
				ids := h.addMany(2000)
				segments, err := filepath.Glob(filepath.Join(h.site, "queues", fakePeer, "*.segment"))
				if err != nil || len(segments) < 4 {
					t.Fatalf("the backlog has %d segments, %v; want several", len(segments), err)
				}
				m := newMarket(streams)
				m.serve(h, 100)
				h.start()
				m.waitSessions(t, int(connections)) // Each with a part of the first 1,024.
				var fresh []string
				for i := range 20 {
					fresh = append(fresh, fmt.Sprintf("<fresh-%d@example.net>", i))
					h.add(fresh[i])
				}
				m.release()
				h.waitQueue()
				m.mu.Lock()
				defer m.mu.Unlock()
				if want := len(ids) + len(fresh); len(m.order) != want || len(m.taken) != want {
					t.Errorf("%d offers and %d transfers, want %d of each", len(m.order), len(m.taken), want)
				}
				for _, id := range fresh {
					// A connection can be slow to offer what it was given, while the
					// others go on. So only what its own did before counts.
					session, before := m.offers[id][0], 0
					for _, earlier := range m.order[1024:max(1024, slices.Index(m.order, id))] {
						if m.offers[earlier][0] == session {
							before++
						}
					}
					if before > 100 {
						t.Errorf("%s came after %d others on its connection; want it right after what delivery had taken", id, before)
					}
				}
				if at := slices.Index(m.order, ids[0]); at < 1024 {
					t.Errorf("the oldest article was offer %d; want newer segments first", at)
				}
			})
		})
	}
}

// An article that was withdrawn after it was queued is not sent, although its
// body is still there. One whose body is overwritten is not even offered.
func TestArticlesThatAreGoneAreNotSent(t *testing.T) {
	const (
		withdrawn   = "<withdrawn@example.net>"
		overwritten = "<overwritten@example.net>"
		there       = "<there@example.net>"
	)
	bothModes(t, func(t *testing.T, streams bool) {
		h := newHarness(t, harnessOptions{connections: 1})
		h.add(withdrawn)
		h.enqueue(overwritten, spool.Token{BufferID: [16]byte{1}, Length: 1}, h.queued)
		h.add(there)
		cancel := articles.Article{History: articles.History{MessageID: "<cancel@example.net>", PostedAt: h.queued, ArrivedAt: h.queued}}
		err := h.history.Record(t.Context(), cancel, func(filing articles.Filing) error { return filing.Withdraw(withdrawn) })
		if err != nil {
			t.Fatal(err)
		}
		m := newMarket(streams)
		m.serve(h, 1)
		m.release()
		h.start()
		h.waitQueue()
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.taken[there] != 1 || len(m.taken) != 1 {
			t.Errorf("the peer got %v; want only %s", m.taken, there)
		}
		if len(m.offers[overwritten]) != 0 || !streams && len(m.offers[withdrawn]) != 0 {
			t.Errorf("offered: %v", m.offers)
		}
	})
}

// What the peer has answered before gonn stops is not offered again by the next
// process. What it has not answered is.
func TestAnsweredArticlesStayAnsweredAfterAStop(t *testing.T) {
	const (
		answered = "<answered@example.net>"
		open     = "<open@example.net>"
	)
	bothModes(t, func(t *testing.T, streams bool) {
		h := newHarness(t, harnessOptions{connections: 1})
		h.add(answered)
		h.add(open)
		h.peer.play(func(w *wire) error {
			capabilities, offer, accept := ihaveCapabilities, "IHAVE ", "435 Not wanted"
			if streams {
				capabilities, offer, accept = streamingCapabilities, "CHECK ", "438 "+answered
			}
			if err := capabilities(w); err != nil {
				return err
			}
			if err := w.expect(offer + answered); err != nil {
				return err
			}
			if streams {
				if err := w.expect(offer + open); err != nil {
					return err
				}
			}
			if err := w.send(accept); err != nil {
				return err
			}
			if !streams {
				return w.expect(offer + open)
			}
			return nil
		})
		h.start()
		h.waitFor("the answer", func() bool { return h.counts().Refused == 1 })
		h.stop() // No round has saved the answer.
		if err := h.service.Close(); err != nil {
			t.Fatal(err)
		}
		entries, err := peerqueue.Read(filepath.Join(h.site, "queues", fakePeer))
		if err != nil || len(entries) != 1 || entries[0].MessageID != open {
			t.Errorf("queued after the stop: %+v, %v; want %s", entries, err, open)
		}
	})
}
