package nntp_test

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
)

// heldFiling is a filing that waits until the test lets it go on, and counts the
// articles that have come so far.
type heldFiling struct {
	begun atomic.Int64
	goOn  chan struct{}
}

func (h *heldFiling) file() {
	h.begun.Add(1)
	<-h.goOn
}

// While articles are not filed yet, a session takes in no more than about 1 MiB of
// them, so that a peer that sends large ones as fast as it can does not use up the
// memory. All of them are filed in the end.
func TestSessionReadsAheadAtMostAMegabyte(t *testing.T) {
	for name, test := range map[string]struct{ size, most int }{
		"many large articles":               {200 << 10, 1<<20/(200<<10) + 1}, // One more is read and waits.
		"articles larger than what is held": {1100 << 10, 1 + 1},
	} {
		t.Run(name, func(t *testing.T) {
			inBubble(t, func(t *testing.T) {
				held := &heldFiling{goOn: make(chan struct{})}
				s := newTestSite(t, siteOptions{maxBytes: 1200 << 10, filing: held.file})
				c := s.feed()
				const articles = 12
				body := strings.Repeat(strings.Repeat("x", 70)+"\r\n", test.size/72)
				id := func(i int) string { return fmt.Sprintf("<ahead%d@example.net>", i) }
				var sent atomic.Int64
				go func() {
					for i := range articles {
						_, _ = fmt.Fprintf(c.conn, "TAKETHIS %s\r\n%s", id(i), wire(feedArticle(id(i), carriedGroup, body)))
						sent.Add(1)
					}
				}()
				synctest.Wait()
				if got := int(sent.Load()); got > test.most {
					t.Errorf("the session took in %d articles of %d bytes while none was filed, want at most %d", got, test.size, test.most)
				}
				close(held.goOn)
				for i := range articles {
					c.expectLine("239 " + id(i))
				}
			})
		})
	}
}

// Articles that come with IHAVE are filed by the ingest workers too, so that no
// more are filed at once than the operator allows.
func TestIHAVETakesAnIngestWorker(t *testing.T) {
	inBubble(t, func(t *testing.T) {
		held := &heldFiling{goOn: make(chan struct{})}
		s := newTestSite(t, siteOptions{filing: held.file})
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
		close(held.goOn)
		for _, c := range clients {
			c.expect(235)
		}
	})
}
