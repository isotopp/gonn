package nntp_test

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
)

// heldFiling is a filing that waits until the test lets it go on, and counts the
// articles that have come so far.
type heldFiling struct {
	begun atomic.Int64
	goOn  chan struct{}
	// release lets all go on. A test that fails must do it too, or its site cannot close.
	release func()
}

func newHeldFiling() *heldFiling {
	goOn := make(chan struct{})
	return &heldFiling{goOn: goOn, release: sync.OnceFunc(func() { close(goOn) })}
}

func (h *heldFiling) file() {
	h.begun.Add(1)
	<-h.goOn
}

// While articles are not filed yet, a session takes in no more than about 1 MiB of
// them, so that a peer that sends large ones as fast as it can does not use up the
// memory. All of them are filed in the end.
func TestSessionReadsAheadAtMostAMegabyte(t *testing.T) {
	filed, refused := "239 ", "439 "
	body := func(size int) string { return "\r\n" + strings.Repeat(strings.Repeat("x", 70)+"\r\n", size/72) }
	for name, test := range map[string]struct {
		size, most int
		rest       string // Of the article, after its first header fields.
		reply      string
	}{
		"many large articles":               {200 << 10, 1<<20/(200<<10) + 1, body(200 << 10), filed}, // One more is read and waits.
		"articles larger than what is held": {1100 << 10, 1 + 1, body(1100 << 10), filed},
		// gonn keeps the header of an article above the limit, to look for its ID.
		"articles above the limit, of long headers": {1100 << 10, 1 + 1,
			strings.Repeat("X-Long: "+strings.Repeat("x", 70)+"\r\n", 1100<<10/80) + body(200<<10), refused},
	} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, func(t *testing.T) {
				held := newHeldFiling()
				s := newTestSite(t, siteOptions{maxBytes: 1200 << 10, filing: held.file})
				defer held.release()
				busy, c := s.feed(), s.feed()
				for i := range ingestLimit { // They keep the workers from the session.
					other := fmt.Sprintf("<busy%d@example.net>", i)
					busy.write("TAKETHIS " + other + "\r\n" + wire(feedArticle(other, carriedGroup, "body\r\n")))
				}
				synctest.Wait()
				const articles = 12
				id := func(i int) string { return fmt.Sprintf("<ahead%d@example.net>", i) }
				var sent atomic.Int64
				go func() {
					for i := range articles {
						_, _ = fmt.Fprintf(c.conn, "TAKETHIS %s\r\n%s", id(i), wire(strings.TrimSuffix(feedArticle(id(i), carriedGroup, ""), "\r\n")+test.rest))
						sent.Add(1)
					}
				}()
				synctest.Wait()
				if got := int(sent.Load()); got > test.most {
					t.Errorf("the session took in %d articles of %d bytes while none was filed, want at most %d", got, test.size, test.most)
				}
				held.release()
				for i := range articles {
					c.expectLine(test.reply + id(i))
				}
				for range ingestLimit {
					busy.expect(239)
				}
			})
		})
	}
}

// Articles that come with IHAVE are filed by the ingest workers too, so that no
// more are filed at once than the operator allows.
func TestIHAVETakesAnIngestWorker(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		held := newHeldFiling()
		s := newTestSite(t, siteOptions{filing: held.file})
		defer held.release()
		var clients []*client
		for i := range ingestLimit + 2 {
			c := s.feed()
			id := fmt.Sprintf("<worker%d@example.net>", i)
			c.do("IHAVE "+id, 335)
			c.write(wire(feedArticle(id, carriedGroup, "body\r\n")))
			clients = append(clients, c)
		}
		synctest.Wait()
		if got := held.begun.Load(); got != ingestLimit {
			t.Errorf("%d articles are filed at once, want %d", got, ingestLimit)
		}
		held.release()
		for _, c := range clients {
			c.expect(235)
		}
	})
}

// A sender that goes in the middle of an article does not keep its Message-ID from
// others until a worker is free.
func TestABrokenIHAVEWaitsForNoWorker(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		held := newHeldFiling()
		s := newTestSite(t, siteOptions{filing: held.file})
		defer held.release()
		busy := s.feed()
		for i := range ingestLimit {
			id := fmt.Sprintf("<busy%d@example.net>", i)
			busy.write("TAKETHIS " + id + "\r\n" + wire(feedArticle(id, carriedGroup, "body\r\n")))
		}
		gone := s.feed()
		gone.do("IHAVE <broken@example.net>", 335)
		gone.write("Path: x\r\n")
		_ = gone.raw.Close()
		synctest.Wait()
		s.feed().do("IHAVE <broken@example.net>", 335)
		held.release()
		for range ingestLimit {
			busy.expect(239)
		}
	})
}
