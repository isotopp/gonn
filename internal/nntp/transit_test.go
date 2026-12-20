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
		"IHAVE <id@example.net>", "CHECK <id@example.net>", "MODE STREAM", "MODE STREAM now", "POST", "ARTICLE 1", "HEAD 1",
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
	for _, command := range []string{"MODE", "MODE OTHER", "POST", "ARTICLE 1", "GROUP " + carriedGroup, "LIST", "UNKNOWN"} {
		c.write(command + "\r\n")
		c.expectLine("500 Command unavailable")
	}
	c.do("QUIT", 205)
	c.expectClosed()
}

// Transit is not mode-switching and does not advertise READER, so it
// answers MODE READER with 502 and closes (RFC 3977 §5.3.2), in every
// session state, and after the replies of the commands before it.
func TestTransitRefusesMODEREADER(t *testing.T) {
	const refusal = "502 Transit service only"
	s := newTestSite(t, nntp.TransitRole, siteOptions{})
	for state, name := range sessionStates {
		t.Run(name, func(t *testing.T) {
			c := s.session(nntp.TransitRole, state)
			for _, line := range c.doBlock("HELP", "100 Help text follows") {
				if strings.Contains(line, "READER") {
					t.Errorf("HELP lists %q", line)
				}
			}
			c.exchange("mode  reader ", refusal)
			c.expectClosed()
		})
	}

	c := s.feed()
	const taken = "<taken@example.net>"
	wait := c.writeAsync("CHECK " + taken + "\r\nTAKETHIS " + taken + "\r\n" + wire(feedArticle(taken, carriedGroup, "body\r\n")) +
		"MODE READER\r\n")
	for _, want := range []string{"238 " + taken, "239 " + taken, refusal} {
		c.expectLine(want)
	}
	if err := wait(); err != nil {
		t.Fatal(err)
	}
	c.expectClosed()
}

// IHAVE's replies of RFC 3977 §6.3.2: 335 and 235 for a new article, 435
// for a known one, 436 while another feed transfers it, 437 for an article
// admission rejects, and 501 for an invalid Message-ID.
func TestIHAVEReplies(t *testing.T) { eachService(t, transitServices, testIHAVEReplies) }

func testIHAVEReplies(t *testing.T, role nntp.Role) {
	s := newTestSite(t, role, siteOptions{})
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
	for _, bad := range []string{"IHAVE", "IHAVE <>", "IHAVE id@example.net"} {
		c.write(bad + "\r\n")
		c.expectLine("501 Expected a Message-ID")
	}

	// While one session holds an offer, another is deferred.
	const pending = "<Pending@Example.NET>"
	c.do("IHAVE "+pending, 335)
	other := s.feed()
	other.do("IHAVE "+pending, 436)
	// A rejected transfer that says nothing about the article frees its
	// offer for a retry.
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
		if s.stored(id) {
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
func TestTAKETHISReplies(t *testing.T) { eachService(t, transitServices, testTAKETHISReplies) }

func testTAKETHISReplies(t *testing.T, role nntp.Role) {
	s := newTestSite(t, role, siteOptions{})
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
		if s.stored(id) {
			t.Fatalf("refused %s was filed", id)
		}
	}
	if !s.filed(accepted) || !s.filed(after) {
		t.Fatal("accepted transfers were not filed")
	}
	holder.write(wire(feedArticle(pending, carriedGroup, "held\r\n")))
	holder.expect(235)
}

// CHECK, TAKETHIS and IHAVE check their argument against the message-id of
// RFC 3977 §9.8 and answer 501 if it fails. One that passes, but that RFC
// 5536 §3.1.3 does not allow in an article, is refused and counted: 438
// (RFC 4644 §2.4), 439 after the article is read (§2.5.2), and 435 (RFC
// 3977 §6.3.2). Pipelined replies keep their order and the session goes on.
func TestTransitRefusesMessageIDsNoArticleMayHave(t *testing.T) {
	s := newTestSite(t, nntp.TransitRole, siteOptions{})
	c := s.feed()
	const noAt, bare, taken, offered = "<x.y>", "x.y", "<taken@example.net>", "<offered@example.net>"
	take := func(id string) string {
		return "TAKETHIS " + id + "\r\n" + wire(feedArticle(id, carriedGroup, "body\r\n"))
	}
	wait := c.writeAsync("CHECK " + noAt + "\r\nCHECK " + bare + "\r\nCHECK " + taken + "\r\n" +
		take(noAt) + "CHECK " + offered + "\r\n" + take(bare) + take(noAt) + take(taken) +
		"IHAVE " + noAt + "\r\nIHAVE " + bare + "\r\nIHAVE " + offered + "\r\n")
	for _, want := range []string{
		"438 " + noAt, "501 Expected a Message-ID", "238 " + taken,
		"439 " + noAt, "238 " + offered, "501 Expected a Message-ID", "439 " + noAt, "239 " + taken,
		"435 " + noAt + " Article not wanted", "501 Expected a Message-ID", "335 Send article",
	} {
		c.expectLine(want)
	}
	if err := wait(); err != nil {
		t.Fatal(err)
	}
	c.write(wire(feedArticle(offered, carriedGroup, "offered\r\n")))
	c.expectLine("235 Article transferred")
	if s.filed(noAt) || !s.filed(taken) || !s.filed(offered) {
		t.Fatal("want only the articles with a valid Message-ID filed")
	}
	c.do("CHECK "+taken, 438)
	// CHECK, two TAKETHIS and IHAVE of <x.y>, and CHECK of a known article.
	if got := s.admission.Counters().Refused; got != 5 {
		t.Fatalf("refused transfers = %d, want 5", got)
	}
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
		// <x.y> is a message-id of §9.8 that no article can have (RFC 5536
		// §3.1.3).
		for _, unknown := range []string{"<unknown@example.net>", "<x.y>"} {
			c.exchange(command+" "+unknown, "430 No article with that Message-ID")
		}
		for _, form := range []string{" 1", " 2", ""} {
			c.write(command + form + "\r\n")
			c.expectLine("412 No newsgroup selected")
		}
		for _, bad := range []string{" x", " 0", " 1-2", " <x y>", " x.y"} {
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

// An article whose Path already names this site is refused before it is
// filed, 437 to IHAVE and 439 to TAKETHIS, and counted as refused; the
// tail entry does not count (RFC 5537 sections 3.2 and 3.6). CHECK cannot
// see Path and wants it.
func TestTransitRefusesArticlesThatNameThisSite(t *testing.T) {
	s := newTestSite(t, nntp.TransitRole, siteOptions{})
	c := s.feed()
	naming := func(id, path string) string {
		return strings.Replace(feedArticle(id, carriedGroup, "loop\r\n"), "Path: upstream.example!not-for-mail", "Path: "+path, 1)
	}
	const viaIHAVE, viaTAKETHIS, tail = "<ihave-loop@example.net>", "<takethis-loop@example.net>", "<tail@example.net>"
	c.do("IHAVE "+viaIHAVE, 335)
	c.write(wire(naming(viaIHAVE, "upstream.example!NEWS.example!origin.example!not-for-mail")))
	c.expect(437)
	c.do("CHECK "+viaTAKETHIS, 238)
	wait := c.writeAsync("TAKETHIS " + viaTAKETHIS + "\r\n" + wire(naming(viaTAKETHIS, "news.example!!upstream.example!not-for-mail")))
	c.expectLine("439 " + viaTAKETHIS)
	if err := wait(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{viaIHAVE, viaTAKETHIS} {
		if s.stored(id) {
			t.Fatalf("%s names this site in Path but was filed", id)
		}
	}
	if got := s.admission.Counters().Refused; got != 2 {
		t.Fatalf("refused transfers = %d, want 2", got)
	}
	// They have been here, so they are not wanted again.
	c.do("IHAVE "+viaIHAVE, 435)
	c.do("CHECK "+viaTAKETHIS, 438)

	c.do("IHAVE "+tail, 335)
	c.write(wire(naming(tail, "upstream.example!news")))
	c.expect(235)
	if len(s.delivery.list()) != 1 {
		t.Fatalf("queued %q, want the accepted article", s.delivery.list())
	}
}

// An accepted article is stored, and served, with this site's identity and
// a Path diagnostic before the Path it arrived with (RFC 5537 section
// 3.2.1): "!!" when its leftmost identity is one of the peer's, else
// ".MISMATCH." and the peer's first identity.
func TestTransitStoresTheUpdatedPath(t *testing.T) {
	s := newTestSite(t, nntp.TransitRole, siteOptions{})
	c := s.feed()
	const match, mismatch = "<match@example.net>", "<mismatch@example.net>"
	c.do("IHAVE "+match, 335)
	c.write(wire(feedArticle(match, carriedGroup, "match\r\n")))
	c.expect(235)
	other := strings.Replace(feedArticle(mismatch, carriedGroup, "mismatch\r\n"), "Path: upstream.example!", "Path: other.example!", 1)
	wait := c.writeAsync("TAKETHIS " + mismatch + "\r\n" + wire(other))
	c.expectLine("239 " + mismatch)
	if err := wait(); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		match:    "Path: " + pathIdentity + "!!" + feedIdentity + "!not-for-mail",
		mismatch: "Path: " + pathIdentity + "!.MISMATCH." + feedIdentity + "!other.example!not-for-mail",
	} {
		head := c.doBlock("HEAD "+id, "221 0 "+id+" Headers follow")
		if !slices.Contains(head, want) {
			t.Fatalf("HEAD %s = %q, want %q", id, head, want)
		}
	}
}
