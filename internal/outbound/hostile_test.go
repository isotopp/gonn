package outbound_test

import (
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/peers"
)

// captureLog sends the default logger to a buffer for the test.
func captureLog(t *testing.T) *logBuffer {
	t.Helper()
	log := new(logBuffer)
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(log, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return log
}

// takes has a downstream take one article.
func takes(w *wire, id string) error {
	if err := w.expect("CHECK " + id); err != nil {
		return err
	}
	if err := w.send("238 " + id); err != nil {
		return err
	}
	if err := w.expect("TAKETHIS " + id); err != nil {
		return err
	}
	if err := w.expectArticle(sentArticle(id)); err != nil {
		return err
	}
	return w.send("239 " + id)
}

// A downstream that takes the login and then brings no offer to its end is in the log
// once, with where it fails and why, and once more when it works again. The numbers have
// each failure, and the latest stays to be seen.
func TestADownstreamThatTakesNothing(t *testing.T) {
	const first, second = "<first@example.net>", "<second@example.net>"
	hangs := func(*wire) error { return nil } // The session stays open.
	for name, test := range map[string]struct {
		step   counters.DeliveryStep
		reason string
		play   script // What it does with the second article.
	}{
		"no answer to CHECK": {counters.StepTimeout, "downstream streaming replies timed out", func(w *wire) error {
			if err := w.expect("CHECK " + second); err != nil {
				return err
			}
			return hangs(w)
		}},
		"no answer to TAKETHIS": {counters.StepTimeout, "downstream streaming replies timed out", func(w *wire) error {
			if err := w.expect("CHECK " + second); err != nil {
				return err
			}
			if err := w.send("238 " + second); err != nil {
				return err
			}
			if err := w.expect("TAKETHIS " + second); err != nil {
				return err
			}
			if err := w.expectArticle(sentArticle(second)); err != nil {
				return err
			}
			return hangs(w)
		}},
		"closes after CHECK": {counters.StepSession, "", func(w *wire) error {
			if err := w.expect("CHECK " + second); err != nil {
				return err
			}
			return w.conn.Close()
		}},
	} {
		for _, worked := range []bool{true, false} {
			when := "from the start"
			if worked {
				when = "after it worked"
			}
			t.Run(name+" "+when, func(t *testing.T) {
				log := captureLog(t)
				h := newHarness(t, harnessOptions{connections: 1})
				h.service.SetOfferTimeout(300 * time.Millisecond)
				bad := func(w *wire) error {
					if err := streamingCapabilities(w); err != nil {
						return err
					}
					return test.play(w)
				}
				begin := bad
				if worked {
					h.add(first)
					begin = func(w *wire) error {
						if err := streamingCapabilities(w); err != nil {
							return err
						}
						if err := takes(w, first); err != nil {
							return err
						}
						return test.play(w)
					}
				}
				h.peer.play(begin, bad, bad, func(w *wire) error {
					if err := streamingCapabilities(w); err != nil {
						return err
					}
					if err := takes(w, second); err != nil {
						return err
					}
					return nil
				})
				h.start()
				if worked {
					h.waitQueue()
				}
				h.add(second)
				h.redial(3)
				h.waitFor("the third failure", func() bool { return h.counts().Failures[test.step] == 3 })
				failure := h.service.LastFailure(fakePeer)
				if failure == nil || failure.Step != test.step || !strings.Contains(failure.Text, test.reason) || failure.Over || h.now().Sub(failure.At).Abs() > time.Minute {
					t.Errorf("the latest failure is %+v", failure)
				}
				h.redial(4)
				h.waitQueue()
				if h.settle(); strings.Contains(log.String(), "restored") {
					t.Error("the recovery is in the log a moment after the last failure")
				}
				h.offset.Add(int64(31 * time.Second)) // The connection closes for lack of work.
				h.waitFor("the recovery in the log", func() bool { return strings.Contains(log.String(), "restored") })
				h.stop()

				if got := h.counts().Failures; got != func() (want [5]int64) { want[test.step] = 3; return want }() {
					t.Errorf("failures %v for the steps %v", got, counters.DeliverySteps)
				}
				if failure := h.service.LastFailure(fakePeer); failure == nil || !failure.Over {
					t.Errorf("after it works again, the latest failure is %+v", failure)
				}
				for text, want := range map[string]int{
					`level=WARN msg="outbound session failed" peer=` + fakePeer + " address=" + h.peer.listener.Addr().String() + " step=" + test.step.String() + " error=": 1,
					`level=INFO msg="outbound connection restored" peer=` + fakePeer:                                                                                        1,
					"level=WARN": 1,
				} {
					if got := strings.Count(log.String(), text); got != want {
						t.Errorf("%d times %q in the log; want %d", got, text, want)
					}
				}
				if t.Failed() {
					t.Log(log.String())
				}
			})
		}
	}
}

// A downstream closes the connection on one article and answers all others. That article
// comes again every two seconds, alone or after another one, so failures and answers
// alternate. The log has the failure once, and no recovery until there is one.
func TestADownstreamThatBreaksOffAtOneArticle(t *testing.T) {
	log := captureLog(t)
	const bad = "<bad@example.net>"
	h := newHarness(t, harnessOptions{connections: 2})
	h.freeze()
	var cured atomic.Bool
	answers := func(w *wire) error {
		if err := streamingCapabilities(w); err != nil {
			return err
		}
		for {
			line, err := w.reader.ReadString('\n')
			if err != nil {
				return nil
			}
			id := strings.TrimSpace(strings.TrimPrefix(line, "CHECK "))
			if id == bad && !cured.Load() {
				return w.conn.Close()
			}
			if err := w.send("438 " + id); err != nil {
				return err
			}
		}
	}
	const rounds = 10
	for range 4 * rounds {
		h.peer.play(answers)
	}
	failures := func() int64 { return h.counts().Failures[counters.StepSession] }
	h.start()
	for n := range rounds {
		h.add(fmt.Sprintf("<good-%d@example.net>", n))
		h.waitFor("the answer to the good article", func() bool {
			if h.counts().Refused == int64(n+1) {
				return true
			}
			h.retry()
			return false
		})
		h.settle()
		if n == 0 {
			h.add(bad)
		}
		for want := failures() + 1; failures() < want; {
			h.retry()
			h.settle()
		}
	}
	const failed, restored = "level=WARN msg=\"outbound session failed\"", "level=INFO msg=\"outbound connection restored\""
	if text := log.String(); strings.Count(text, failed) != 1 || strings.Contains(text, restored) {
		t.Errorf("want one failure and no recovery in the log:\n%s", text)
	}

	// Once it has the article, it works, and its connection closes for lack of work.
	cured.Store(true)
	h.retry()
	h.waitFor("the answer to the bad article", func() bool { return h.counts().Refused == rounds+1 })
	h.settle()
	h.offset.Add(int64(31 * time.Second))
	h.waitFor("the recovery in the log", func() bool { return strings.Contains(log.String(), restored) })
	h.stop()
	if text := log.String(); strings.Count(text, failed) != 1 || strings.Count(text, restored) != 1 {
		t.Errorf("want one failure and one recovery in the log:\n%s", text)
	}
}

// A downstream that defers everything works as far as gonn can tell. The number of
// deferred articles shows it.
func TestADownstreamThatDefersAllIsNoFailure(t *testing.T) {
	log := captureLog(t)
	const id = "<deferred@example.net>"
	h := newHarness(t, harnessOptions{connections: 1})
	h.add(id)
	h.peer.play(func(w *wire) error {
		if err := streamingCapabilities(w); err != nil {
			return err
		}
		for {
			if err := w.expect("CHECK " + id); err != nil {
				return nil
			}
			if err := w.send("431 " + id); err != nil {
				return err
			}
		}
	})
	h.start()
	for n := range int64(3) {
		h.waitDeferred(n + 1)
		h.retry()
	}
	h.stop()
	if got := h.counts(); got.Failures != [5]int64{} || h.service.LastFailure(fakePeer) != nil || strings.Contains(log.String(), "level=WARN") {
		t.Errorf("failures %v, %+v\n%s", got.Failures, h.service.LastFailure(fakePeer), log.String())
	}
}

// Failures before the first offer count for their step.
func TestFailuresBeforeTheFirstOffer(t *testing.T) {
	for step, play := range map[counters.DeliveryStep]func(*harness){
		counters.StepConnect: func(h *harness) { _ = h.peer.listener.Close() },
		counters.StepLogin: func(h *harness) {
			h.publish(func(p *peers.Peer) { p.Outbound.Password = "wrong" })
			h.peer.play(func(*wire) error { return nil })
		},
		counters.StepNegotiate: func(h *harness) {
			h.peer.play(func(w *wire) error {
				if err := w.expect("CAPABILITIES"); err != nil {
					return err
				}
				return w.send("400 Not now")
			})
		},
	} {
		t.Run(step.String(), func(t *testing.T) {
			log := captureLog(t)
			h := newHarness(t, harnessOptions{connections: 1})
			h.add("<waits@example.net>")
			play(h)
			h.start()
			h.waitFor("the failure", func() bool { return h.service.LastFailure(fakePeer) != nil })
			h.stop()
			if got := h.counts().Failures; got != func() (want [5]int64) { want[step] = 1; return want }() {
				t.Errorf("failures %v for the steps %v", got, counters.DeliverySteps)
			}
			if want := `msg="outbound connection failed" peer=` + fakePeer + " address=" + h.peer.listener.Addr().String() + " step=" + step.String(); !strings.Contains(log.String(), want) {
				t.Errorf("the log lacks %q:\n%s", want, log.String())
			}
		})
	}
}

// What leaves the queue without a delivery counts by its reason.
func TestDroppedArticlesAreCountedByReason(t *testing.T) {
	h := newHarness(t, harnessOptions{connections: 1})
	const withdrawn = "<withdrawn@example.net>"
	queued := h.queued
	h.queued = time.Now().Add(-h.entry.QueueRetention() - time.Hour)
	h.add("<old@example.net>")
	h.queued = queued
	malformed, err := h.buffer.Store([]byte("Subject: without a Path\r\n\r\nText\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	const malformedID = "<malformed@example.net>"
	if err := h.history.Record(t.Context(), articles.Article{
		History: articles.History{MessageID: malformedID, PostedAt: queued, ArrivedAt: queued},
		Body:    &articles.BodyMetadata{Token: malformed, Newsgroups: []string{fakeGroup}, FiledGroups: []string{fakeGroup}},
	}, nil); err != nil {
		t.Fatal(err)
	}
	h.enqueue(malformedID, malformed, queued)
	overwritten := malformed
	overwritten.Position = 1 << 40 // The buffer has nothing there.
	h.enqueue("<overwritten@example.net>", overwritten, queued)
	h.add(withdrawn)
	cancel := articles.Article{History: articles.History{MessageID: "<cancel@example.net>", PostedAt: queued, ArrivedAt: queued}}
	if err := h.history.Record(t.Context(), cancel, func(filing articles.Filing) error { return filing.Withdraw(withdrawn) }); err != nil {
		t.Fatal(err)
	}
	h.peer.play(func(w *wire) error {
		if err := streamingCapabilities(w); err != nil {
			return err
		}
		for {
			line, err := w.reader.ReadString('\n')
			if err != nil {
				return nil
			}
			if err := w.send("238 " + strings.TrimSuffix(strings.TrimPrefix(line, "CHECK "), "\r\n")); err != nil {
				return err
			}
		}
	})
	h.start()
	h.waitFor("four dropped articles", func() bool {
		sum := int64(0)
		for _, n := range h.counts().Dropped {
			sum += n
		}
		return sum >= 4
	})
	h.stop()
	if got := h.counts().Dropped; got != [4]int64{1, 1, 1, 1} {
		t.Errorf("dropped %v, want one for each of %v", got, counters.DropReasons)
	}
}

// An article can go while the downstream thinks about the offer. gonn then has to end the
// connection, and counts that apart from the replies and the failures.
func TestAnOfferThatGonnEnds(t *testing.T) {
	const id = "<withdrawn@example.net>"
	h := newHarness(t, harnessOptions{connections: 1})
	h.add(id)
	h.peer.play(func(w *wire) error {
		if err := ihaveCapabilities(w); err != nil {
			return err
		}
		if err := w.expect("IHAVE " + id); err != nil {
			return err
		}
		cancel := articles.Article{History: articles.History{MessageID: "<cancel@example.net>", PostedAt: h.queued, ArrivedAt: h.queued}}
		if err := h.history.Record(t.Context(), cancel, func(filing articles.Filing) error { return filing.Withdraw(id) }); err != nil {
			return err
		}
		return w.send("335 Send it")
	})
	h.start()
	h.waitFor("the end of the offer", func() bool { return h.counts().Aborted == 1 })
	h.wantCounts(0, 0, 0)
	if got := h.counts().Failures; got != [5]int64{} {
		t.Errorf("failures: %v", got)
	}
}
