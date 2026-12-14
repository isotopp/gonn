package nntp_test

import (
	"slices"
	"strings"
	"testing"

	"gonn/internal/nntp"
)

// feed is a transit session logged in as the fixture peer.
func (s *testSite) feed() *client {
	s.t.Helper()
	c := s.dial(true)
	c.login(feedUser, feedSecret, 281)
	return c
}

// Transfer commands need a login, and so do the reader commands transit
// does not offer: a client learns nothing before it logs in. The rest are
// unavailable on transit.
func TestTransitCommandsBeforeLogin(t *testing.T) {
	s := newTestSite(t, nntp.TransitRole, siteOptions{})
	c := s.dial(true)
	for _, command := range []string{
		"IHAVE <id@example.net>", "CHECK <id@example.net>", "MODE STREAM", "MODE STREAM now", "MODE READER", "POST", "ARTICLE 1", "HEAD 1",
		"BODY 1", "STAT 1", "GROUP " + carriedGroup, "LISTGROUP", "NEXT", "LAST", "OVER", "HDR Subject", "NEWNEWS * 20260101 000000",
	} {
		c.write(command + "\r\n")
		c.expectLine("480 Authentication required")
	}
	for _, command := range []string{"LIST", "XOVER", "UNKNOWN"} {
		c.write(command + "\r\n")
		c.expectLine("500 Command unavailable")
	}
	c.write("TAKETHIS <id@example.net>\r\n")
	c.expectLine("480 Authentication required")
	c.expectClosed()
}

func TestTransitCommandsAfterLogin(t *testing.T) {
	c := newTestSite(t, nntp.TransitRole, siteOptions{}).feed()
	c.do("MODE STREAM", 203)
	c.do("mode stream", 203)
	c.do("MODE STREAM now", 501)
	for _, command := range []string{"MODE READER", "POST", "ARTICLE 1", "GROUP " + carriedGroup, "LIST", "UNKNOWN"} {
		c.write(command + "\r\n")
		c.expectLine("500 Command unavailable")
	}
	c.do("QUIT", 205)
	c.expectClosed()
}

// IHAVE's replies of RFC 3977 §6.3.2: 335 and 235 for a new article, 435
// for a known one, 436 while another feed transfers it, 437 for an article
// admission rejects, and 501 for an invalid Message-ID.
func TestIHAVEReplies(t *testing.T) {
	s := newTestSite(t, nntp.TransitRole, siteOptions{})
	c := s.feed()
	const accepted = "<Accepted@Example.NET>"
	c.do("IHAVE "+accepted, 335)
	c.write(wire(feedArticle(accepted, carriedGroup, ".leading dot\r\n")))
	c.expectLine("235 Article transferred")
	if !s.filed(accepted) || !slices.Equal(s.delivery.list(), []string{feedPeer + " " + accepted}) {
		t.Fatalf("accepted article not filed and queued from the peer: %q", s.delivery.list())
	}
	c.do("IHAVE "+accepted, 435)
	c.do("IHAVE  "+accepted+" ", 435) // Blanks around the Message-ID.
	for _, bad := range []string{"IHAVE", "IHAVE <no-at-sign>", "IHAVE id@example.net"} {
		c.write(bad + "\r\n")
		c.expectLine("501 Expected a Message-ID")
	}

	// While one session holds an offer, another is deferred.
	const pending = "<Pending@Example.NET>"
	c.do("IHAVE "+pending, 335)
	other := s.feed()
	other.do("IHAVE "+pending, 436)
	// A rejected article frees its offer for a retry.
	c.write(wire("malformed\r\n"))
	c.expect(437)
	other.do("IHAVE "+pending, 335)
	other.write(wire(feedArticle(pending, carriedGroup, "retry\r\n")))
	other.expect(235)
	c.do("IHAVE "+pending, 435)

	for id, raw := range map[string]string{
		"<Mismatch@Example.NET>":  feedArticle("<Different@Example.NET>", carriedGroup, "wrong ID\r\n"),
		"<Uncarried@Example.NET>": feedArticle("<Uncarried@Example.NET>", "local.uncarried", "uncarried\r\n"),
		"<Headless@Example.NET>":  "Message-ID: <Headless@Example.NET>\r\n\r\nno headers\r\n",
		"<TooLarge@Example.NET>":  feedArticle("<TooLarge@Example.NET>", carriedGroup, strings.Repeat("x", maxArticleBytes)+"\r\n"),
	} {
		c.do("IHAVE "+id, 335)
		c.write(wire(raw))
		c.expect(437)
		if s.filed(id) {
			t.Fatalf("rejected %s was filed", id)
		}
	}
	c.do("QUIT", 205)
}

// CHECK's replies of RFC 4644 §2.4: 238 for a wanted article, 431 while
// another feed transfers it, 438 for a known one, 501 for an invalid
// Message-ID. The replies echo the Message-ID.
func TestCHECKReplies(t *testing.T) {
	s := newTestSite(t, nntp.TransitRole, siteOptions{})
	const known, pending, wanted = "<Known@Example.NET>", "<Pending@Example.NET>", "<Wanted@Example.NET>"
	s.file(known, carriedGroup, "known\r\n")
	holder := s.feed()
	holder.do("IHAVE "+pending, 335)

	c := s.feed()
	wait := c.writeAsync("CHECK " + wanted + "\r\nCHECK " + pending + "\r\nCHECK " + known + "\r\nCHECK not-an-id\r\n")
	c.expectLine("238 " + wanted)
	c.expectLine("431 " + pending)
	c.expectLine("438 " + known)
	c.expectLine("501 Expected a Message-ID")
	if err := wait(); err != nil {
		t.Fatal(err)
	}
	// A CHECK reserves nothing.
	c.do("CHECK "+wanted, 238)
}

// TAKETHIS's replies of RFC 4644 §2.5, pipelined: 239 for an accepted
// article, 439 for a known, rejected, oversized or concurrently transferred
// one, and 501 for an invalid Message-ID, whose article is read and
// dropped. The replies keep the order of the commands.
func TestTAKETHISReplies(t *testing.T) {
	s := newTestSite(t, nntp.TransitRole, siteOptions{})
	const accepted, mismatch, oversized, pending, after = "<Accepted@Example.NET>", "<Mismatch@Example.NET>",
		"<Oversized@Example.NET>", "<Pending@Example.NET>", "<After@Example.NET>"
	holder := s.feed()
	holder.do("IHAVE "+pending, 335)

	c := s.feed()
	take := func(id, raw string) string { return "TAKETHIS " + id + "\r\n" + wire(raw) }
	raw := feedArticle(accepted, carriedGroup, ".leading dot\r\n")
	wait := c.writeAsync(take(accepted, raw) + take(accepted, raw) +
		take(mismatch, feedArticle("<Different@Example.NET>", carriedGroup, "wrong ID\r\n")) +
		take("not-an-id", raw) +
		take(oversized, feedArticle(oversized, carriedGroup, strings.Repeat("x", maxArticleBytes)+"\r\n")) +
		take(pending, feedArticle(pending, carriedGroup, "racing\r\n")) +
		take(after, feedArticle(after, carriedGroup, "after the rejections\r\n")))
	c.expectLine("239 " + accepted)
	c.expectLine("439 " + accepted)
	c.expectLine("439 " + mismatch)
	c.expectLine("501 Expected a Message-ID")
	c.expectLine("439 " + oversized)
	c.expectLine("439 " + pending)
	c.expectLine("239 " + after)
	if err := wait(); err != nil {
		t.Fatal(err)
	}
	c.do("CHECK "+after, 438)
	c.do("IHAVE "+accepted, 435)
	for _, id := range []string{mismatch, oversized, pending, "<Different@Example.NET>"} {
		if s.filed(id) {
			t.Fatalf("refused %s was filed", id)
		}
	}
	if !s.filed(accepted) || !s.filed(after) {
		t.Fatal("accepted transfers were not filed")
	}
	holder.write(wire(feedArticle(pending, carriedGroup, "held\r\n")))
	holder.expect(235)
}

// HEAD and STAT of RFC 3977 §6.2.2 and §6.2.4 on transit: by Message-ID as
// on the reader service, with article number 0, and 430 if unknown. The
// number and no-argument forms answer 412, since transit has no selected
// group (§3.4: a missing prerequisite still gives the specific code).
// Every carried group counts, and CAPABILITIES does not change.
func TestTransitHEADAndSTAT(t *testing.T) {
	s := newTestSite(t, nntp.TransitRole, siteOptions{})
	const one, both = "<one@example.net>", "<both@example.net>"
	s.file(one, carriedGroup, "one\r\n")
	s.file(both, hiddenGroup+","+carriedGroup, "both\r\n")
	c := s.feed()

	c.write("STAT " + one + "\r\n")
	c.expectLine("223 0 " + one + " Article exists")
	c.write("stat  " + both + " \r\n")
	c.expectLine("223 0 " + both + " Article exists")
	head := c.doBlock("HEAD "+both, "221 0 "+both+" Headers follow")
	if !slices.Contains(head, "Message-ID: "+both) || !slices.Contains(head, "Xref: "+pathIdentity+" "+hiddenGroup+":1 "+carriedGroup+":2") ||
		slices.Contains(head, "") || slices.Contains(head, "both") {
		t.Fatalf("head %q", head)
	}
	for _, command := range []string{"HEAD", "STAT"} {
		c.write(command + " <unknown@example.net>\r\n")
		c.expectLine("430 No article with that Message-ID")
		for _, form := range []string{" 1", " 2", ""} {
			c.write(command + form + "\r\n")
			c.expectLine("412 No newsgroup selected")
		}
		for _, bad := range []string{" x", " 0", " 1-2"} {
			c.write(command + bad + "\r\n")
			c.expectLine("501 Expected an article number or Message-ID")
		}
	}
	if got := c.capabilities(); !slices.Equal(got, []string{"VERSION 2", "IHAVE", "STREAMING"}) {
		t.Fatalf("capabilities %q", got)
	}
	// HEAD and STAT answer in order with the streaming replies before them.
	wait := c.writeAsync("CHECK <wanted@example.net>\r\nSTAT " + one + "\r\n")
	c.expectLine("238 <wanted@example.net>")
	c.expectLine("223 0 " + one + " Article exists")
	if err := wait(); err != nil {
		t.Fatal(err)
	}
}
