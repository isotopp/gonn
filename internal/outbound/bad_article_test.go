package outbound_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/peerqueue"
	"github.com/isotopp/gonn/internal/peers"
)

// An article that breaks every session in which it is offered, or whose body
// cannot be read, does not hold up the others (US-02). There is always
// another article here, so only the first session can end without taking one.
func TestABadArticleDoesNotHoldUpOthers(t *testing.T) {
	const bad = "<bad@example.net>"
	for _, what := range []string{"breaks at the offer", "breaks at the body", "unreadable"} {
		for _, connections := range []peers.Connections{1, 4} {
			for _, backlog := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s, %d connections, older segments %v", what, connections, backlog), func(t *testing.T) {
					bothModes(t, func(t *testing.T, streams bool) {
						h := newHarness(t, harnessOptions{
							connections: connections, unreadable: what == "unreadable",
							queue: peerqueue.Options{SegmentSize: 1500}, // About 20 articles.
						})
						m := newMarket(streams)
						m.bad, m.badBody = bad, what == "breaks at the body"
						add := func(n int) {
							for range n {
								h.add(fmt.Sprintf("<good-%d@example.net>", m.others))
								m.update(func() { m.others++ })
							}
						}
						if backlog {
							add(50)
							h.queued = h.queued.Add(-2 * time.Hour) // The next one starts a segment.
						}
						if what == "unreadable" {
							h.addUnreadable(bad)
						} else {
							h.add(bad)
						}
						add(12) // More than a window.

						m.serve(h, 200)
						m.release()
						h.start()
						deadline := time.Now().Add(fakeWait)
						for meanwhile := 0; ; {
							m.mu.Lock()
							sessions, missing, stalls := m.sessions, m.others-len(m.taken), m.stalls
							m.mu.Unlock()
							if missing == 0 && meanwhile == 5 {
								if connections == 1 && stalls > 1 {
									t.Errorf("%d sessions ended without taking an article while others waited", stalls)
								}
								break
							}
							if time.Now().After(deadline) {
								t.Fatalf("%d articles have not arrived after %d sessions", missing, sessions)
							}
							if sessions > meanwhile && meanwhile < 5 || missing == 0 {
								meanwhile++
								add(1)
							}
							h.retry()
							time.Sleep(5 * time.Millisecond) // Pacing.
						}
						h.waitQueue(bad)
						if len(m.doubled) != 0 {
							t.Errorf("offered twice at once: %v", m.doubled)
						}
					})
				})
			}
		}
	}
}

// An article whose body cannot be read waits for its retry like any other, and is
// not looked at again and again.
func TestUnreadableArticleWaits(t *testing.T) {
	t.Parallel()
	h := newHarness(t, harnessOptions{unreadable: true})
	h.addUnreadable("<bad@example.net>")
	h.freeze()
	h.start()
	h.settle()
	h.stop()
	queue := h.service.OpenQueues()[0].Queue
	for after, want := range map[time.Duration]int{0: 0, retryAdvance: 1} {
		entries, err := queue.Take(h.now().Add(after), time.Time{}, 1)
		if err != nil || len(entries) != want {
			t.Errorf("%v later Take returns %d articles, %v; want %d", after, len(entries), err, want)
		}
		queue.Release(entries)
	}
}
