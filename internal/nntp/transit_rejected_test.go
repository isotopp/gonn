package nntp_test

import (
	"crypto/tls"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/site"
)

// transferWays are the two ways to transfer an article: each sends it and
// checks that it is rejected, or accepted.
var transferWays = map[string]func(c *client, id, block string, accepted bool){
	"IHAVE": func(c *client, id, block string, accepted bool) {
		c.t.Helper()
		c.do("IHAVE "+id, 335)
		c.write(block)
		c.expect(map[bool]int{true: 235, false: 437}[accepted])
	},
	"TAKETHIS": func(c *client, id, block string, accepted bool) {
		c.t.Helper()
		wait := c.writeAsync("TAKETHIS " + id + "\r\n" + block)
		c.expectLine(fmt.Sprintf("%d %s", map[bool]int{true: 239, false: 439}[accepted], id))
		if err := wait(); err != nil {
			c.t.Fatal(err)
		}
	},
}

// A peer transfers an article gonn decides against once: after that its
// Message-ID is in history, and an offer gets 435 or 438 (RFC 3977 section
// 6.3.2, RFC 4644 section 2.4) and counts as refused. A transfer that says
// nothing about the offered article leaves it wanted, and a good copy is
// accepted.
func TestTransitSecondOfferOfARejectedArticle(t *testing.T) {
	const remembered, wanted = true, false
	change := func(old, new string) func(string) string {
		return func(id string) string {
			return wire(strings.Replace(feedArticle(id, carriedGroup, "body\r\n"), old, new, 1))
		}
	}
	dated := func(ahead time.Duration) func(string) string {
		return func(id string) string {
			return wire(feedArticleAt(time.Now().Add(ahead), id, carriedGroup, "body\r\n"))
		}
	}
	large := strings.Repeat("x", maxArticleBytes) + "\r\n"
	s := newTestSite(t, siteOptions{})
	c := s.feed()
	ids := 0
	for name, test := range map[string]struct {
		block func(id string) string
		want  bool
	}{
		"no carried group":         {change(carriedGroup, "other.group"), remembered},
		"unapproved":               {change(carriedGroup, moderatedGroup), remembered},
		"too old":                  {dated(-site.DefaultArticleSettings().HistoryWindow - time.Hour), remembered},
		"future":                   {dated(48 * time.Hour), remembered},
		"too large":                {change("body\r\n", large), remembered},
		"too large, other ID":      {change("Message-ID: <", "X-Pad: "+large+"Message-ID: <x"), wanted},
		"Path names the site":      {change("Path: ", "Path: "+pathIdentity+"!"), remembered},
		"invalid From":             {change("poster@example.net", "poster"), remembered},
		"bad framing":              {change("body\r\n", "bo\rdy\r\n"), wanted},
		"too large, bad framing":   {change("body\r\n", large+"bo\rdy\r\n"), wanted},
		"another Message-ID":       {change("Message-ID: <", "Message-ID: <x"), wanted},
		"no Message-ID":            {change("Message-ID: ", "X-ID: "), wanted},
		"no Path":                  {change("Path: ", "X-Path: "), wanted},
		"invalid Path":             {change("!not-for-mail", "!host.example"), wanted},
		"invalid Path, other Path": {change("Path: upstream.example!", "Path: "+pathIdentity+"!a b!"), wanted},
	} {
		for way, transfer := range transferWays {
			t.Run(name+" over "+way, func(t *testing.T) {
				ids++
				id := fmt.Sprintf("<rejected-%d@example.net>", ids)
				queued := len(s.delivery.list())
				transfer(c, id, test.block(id), false)
				if test.want == wanted {
					c.do("CHECK "+id, 238)
					transfer(c, id, wire(feedArticle(id, carriedGroup, "good\r\n")), true)
					return
				}
				first := s.admission.Counters().Refused
				c.do("CHECK "+id, 438)
				c.do("IHAVE "+id, 435)
				if got := s.admission.Counters().Refused; got != first+2 {
					t.Fatalf("refused = %d after two offers, want %d", got, first+2)
				}
				if s.stored(id) || len(s.delivery.list()) != queued {
					t.Fatal("the rejected article was stored or queued")
				}
			})
		}
	}
}

// A transfer that breaks off decides nothing: the article is still wanted.
func TestTransitBrokenTransferIsNotRemembered(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	const id = "<broken@example.net>"
	for _, command := range []string{"IHAVE ", "TAKETHIS "} {
		broken := s.feed()
		if command == "IHAVE " {
			broken.do(command+id, 335)
		} else {
			broken.write(command + id + "\r\n")
		}
		// More than the limit, so that only the missing end keeps it out of history.
		broken.write(feedArticle(id, "other.group", strings.Repeat("x", maxArticleBytes)+"\r\n"))
		if err := broken.conn.(*tls.Conn).CloseWrite(); err != nil {
			t.Fatal(err)
		}
		broken.expectClosed()
		if s.filed(id) {
			t.Fatalf("%sleft a broken transfer in history", command)
		}
	}
}

// An oversized TAKETHIS waits for its turn as any other: pipelined behind a
// good transfer of the same ID it is refused as known, while another feed
// holds the ID it decides nothing, and a repeated one finds the entry. Each
// gets 439, in order.
func TestTransitOversizedTAKETHISInThePipeline(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	const good, held, large = "<good@example.net>", "<held@example.net>", "<large@example.net>"
	holder := s.feed()
	holder.do("IHAVE "+held, 335)
	c := s.feed()
	take := func(id, body string) string {
		return "TAKETHIS " + id + "\r\n" + wire(feedArticle(id, carriedGroup, body))
	}
	oversized := strings.Repeat("x", maxArticleBytes) + "\r\n"
	wait := c.writeAsync(take(good, "good\r\n") + take(good, oversized) + take(held, oversized) + take(large, oversized) + take(large, "small\r\n"))
	for _, want := range []string{"239 " + good, "439 " + good, "439 " + held, "439 " + large, "439 " + large} {
		c.expectLine(want)
	}
	if err := wait(); err != nil {
		t.Fatal(err)
	}
	if !s.stored(good) || s.filed(held) || !s.filed(large) || s.stored(large) {
		t.Fatal("want the good article stored, the large one in history only, and the held one unknown")
	}
	holder.write(wire(feedArticle(held, carriedGroup, "held\r\n")))
	holder.expect(235)
	// The three oversized ones are rejected, and the small one is known.
	if got, want := s.decisions(), (decisions{accepted: 2, rejected: 3, refused: 1}); got != want {
		t.Fatalf("counted %+v, want %+v", got, want)
	}
}
