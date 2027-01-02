package nntp_test

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/isotopp/gonn/internal/nntp"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/spamfilter"
)

const yEncBody = "=ybegin line=128 size=20 name=a.bin\r\n)*+,-./0123456789:;<=\r\n=yend size=20\r\n"

// spamFilter is a filter with the check for binaries in mode.
func spamFilter(mode spamfilter.Mode) *spamfilter.Filter {
	settings := spamfilter.DefaultSettings()
	settings.Binary = mode
	return spamfilter.New(settings)
}

// usePeers hands the site a registry.
func (s *testSite) usePeers(registry peers.Registry) {
	s.flow.Publish(registry)
	s.sessions.Publish(nntp.Settings{Registry: registry, PathIdentity: pathIdentity})
}

// A peer cannot tell from the reply whether its article was dropped. In the
// other modes, and from a peer that is only reported, the article is accepted.
func TestTransitSpam(t *testing.T) {
	for _, c := range []struct {
		mode       spamfilter.Mode
		reportOnly bool
		dropped    bool
	}{{spamfilter.Off, false, false}, {spamfilter.Report, false, false}, {spamfilter.Drop, false, true}, {spamfilter.Drop, true, false}} {
		s := newTestSite(t, siteOptions{spam: spamFilter(c.mode)})
		if c.reportOnly {
			peer, _ := fixtures.registry.Lookup(feedPeer)
			peer.SpamReportOnly = true
			registry, err := fixtures.registry.WithPeer(peer)
			if err != nil {
				t.Fatal(err)
			}
			s.usePeers(registry)
		}
		feed := s.feed()
		replies := map[bool][]string{}
		for spam, body := range map[bool]string{false: "body\r\n", true: yEncBody} {
			for _, command := range []string{"IHAVE", "TAKETHIS"} {
				id := fmt.Sprintf("<%s-%t@example.net>", strings.ToLower(command), spam)
				block := wire(feedArticle(id, carriedGroup, body))
				if command == "IHAVE" {
					feed.do("IHAVE "+id, 335)
					feed.write(block)
				} else {
					wait := feed.writeAsync("TAKETHIS " + id + "\r\n" + block)
					defer wait()
				}
				replies[spam] = append(replies[spam], strings.ReplaceAll(feed.line(), id, "ID"))
				dropped := spam && c.dropped
				if s.stored(id) == dropped || !s.filed(id) {
					t.Errorf("%+v, %s %s: stored %t, in history %t", c, command, id, s.stored(id), s.filed(id))
				}
				feed.do("CHECK "+id, 438)
			}
		}
		if good, spam := strings.Join(replies[false], "\n"), strings.Join(replies[true], "\n"); good != spam || good != "235 Article transferred\n239 ID" {
			t.Errorf("%+v: replies %q to good articles, %q to spam", c, good, spam)
		}
		want := int64(0)
		if c.dropped {
			want = 2
		}
		if got := s.admission.Counters(); got.Spam != want || got.Accepted != 4-want || len(s.delivery.list()) != int(4-want) {
			t.Errorf("%+v: %d dropped, %d accepted, queued %q", c, got.Spam, got.Accepted, s.delivery.list())
		}
	}
}

// A copy in the group spam makes no difference to the peers: none is offered it,
// and none can ask for it.
func TestTransitCopiesOfSpam(t *testing.T) {
	s := newTestSite(t, siteOptions{spamBuffer: true, spam: spamFilter(spamfilter.Drop)})
	c := s.feed()
	for way, transfer := range transferWays {
		id := "<" + strings.ToLower(way) + "@example.net>"
		transfer(c, id, wire(feedArticle(id, carriedGroup, yEncBody)), true)
		if !s.stored(id) {
			t.Errorf("%s: no copy", way)
		}
		c.do("CHECK "+id, 438)
		c.do("STAT "+id, 430)
		c.do("HEAD "+id, 430)
	}
	if got := s.admission.Counters(); got.Spam != 2 || got.Accepted != 0 || len(s.delivery.list()) != 0 {
		t.Errorf("%d dropped, %d accepted, queued %q", got.Spam, got.Accepted, s.delivery.list())
	}
}

// Two peers that send the same article at once cause one drop, and later neither
// can offer it.
func TestTwoPeersWithTheSameSpam(t *testing.T) {
	s := newTestSite(t, siteOptions{spam: spamFilter(spamfilter.Drop)})
	peer, _ := fixtures.registry.Lookup(feedPeer)
	other := peers.Peer{Name: "other", Inbound: &peers.Inbound{Username: "other-login", Verifier: peer.Inbound.Verifier}, PathIdentities: []string{feedIdentity}}
	registry, err := fixtures.registry.WithPeer(other)
	if err != nil {
		t.Fatal(err)
	}
	s.usePeers(registry)
	second := s.dial(true)
	second.login(other.Inbound.Username, feedSecret, 281)
	clients := []*client{s.feed(), second}
	const id = "<spam@example.net>"
	replies := make([]string, len(clients))
	var sending sync.WaitGroup
	for i, c := range clients {
		wait := c.writeAsync("TAKETHIS " + id + "\r\n" + wire(feedArticle(id, carriedGroup, yEncBody)))
		sending.Go(func() {
			replies[i], _ = c.r.ReadString('\n')
			_ = wait()
		})
	}
	sending.Wait()
	taken := 0
	for _, reply := range replies {
		switch reply {
		case "239 " + id + "\r\n":
			taken++
		case "439 " + id + "\r\n":
		default:
			t.Errorf("reply %q", reply)
		}
	}
	for _, c := range clients {
		c.do("CHECK "+id, 438)
		c.do("IHAVE "+id, 435)
	}
	if got := s.admission.Counters().Spam; got != 1 || taken != 1 {
		t.Errorf("%d dropped, %d replies of an accepted article; want one of each", got, taken)
	}
}
