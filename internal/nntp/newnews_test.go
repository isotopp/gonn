package nntp_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"gonn/internal/metadata"
	"gonn/internal/nntp"
)

const newnewsReply = "230 List of new articles follows"

// newnewsSite is a reader site on the NEWGROUPS clock and zone. arrive
// files an article that arrives at the time.
func newnewsSite(t *testing.T) (s *testSite, arrive func(at time.Time, id, newsgroups string)) {
	t.Helper()
	clock := newgroupsNow
	s = newTestSite(t, nntp.ReaderRole, siteOptions{now: func() time.Time { return clock }})
	return s, func(at time.Time, id, newsgroups string) {
		t.Helper()
		clock = at
		s.file(id, newsgroups, "body\r\n")
		clock = newgroupsNow
	}
}

// NEWNEWS of RFC 3977 §7.4: the Message-IDs of the articles that arrived
// at or after the time in the visible groups the wildmat selects, each
// once.
func TestNewnews(t *testing.T) {
	s, arrive := newnewsSite(t)
	noon := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	const (
		old    = "<old@example.net>"
		empty  = "<empty@example.net>"
		cross  = "<cross@example.net>"
		hidden = "<hidden@example.net>"
		mixed  = "<mixed@example.net>"
	)
	arrive(noon.Add(-48*time.Hour), old, carriedGroup)
	arrive(noon, empty, emptyGroup)
	arrive(noon.Add(time.Second), cross, carriedGroup+","+emptyGroup)
	arrive(noon.Add(2*time.Second), hidden, hiddenGroup)
	arrive(noon.Add(3*time.Second), mixed, hiddenGroup+","+carriedGroup+",other.uncarried")
	c := s.reader()
	for _, test := range []struct {
		args string
		want []string
	}{
		// The newest article comes first; RFC 3977 §7.4.2 leaves the order
		// to the server.
		{"* 19700101 000000 GMT", []string{mixed, cross, empty, old}},
		{"* 20261210 120000 GMT", []string{mixed, cross, empty}},
		{"* 20261210 120001 GMT", []string{mixed, cross}},
		{"* 20261210 120003 GMT", []string{mixed}},
		// An empty list is a valid answer (§7.4.2).
		{"* 20261210 120004 GMT", nil},
		{"* 20991231 235959 GMT", nil},
		// Date and time are those of NEWGROUPS: two digits of the year, GMT
		// in any case, and the server's zone, two hours ahead, without it.
		{"* 261210 120001 gmt", []string{mixed, cross}},
		{"* 20261210 140001", []string{mixed, cross}},
		// The last pattern that matches a group decides (§4.1).
		{carriedGroup + " 20261209 000000 GMT", []string{mixed, cross}},
		{emptyGroup + " 20261201 000000 GMT", []string{cross, empty}},
		{"local.*,!local.c* 20261201 000000 GMT", []string{cross, empty}},
		{"*,!local.* 20261201 000000 GMT", nil},
		// A hidden group gives nothing away, nor does an uncarried one.
		{hiddenGroup + " 20261201 000000 GMT", nil},
		{"other.* 20261201 000000 GMT", nil},
	} {
		t.Run(test.args, func(t *testing.T) {
			expectLines(t, c.doBlock("NEWNEWS "+test.args, newnewsReply), test.want...)
		})
	}
}

// NEWNEWS with arguments RFC 3977 §7.4.1 does not allow answers 501
// (§3.2.1), and leaves the session usable.
func TestNewnewsInvalidArguments(t *testing.T) {
	c := newTestSite(t, nntp.ReaderRole, siteOptions{}).reader()
	for _, test := range []struct{ args, want string }{
		{"", "501 Invalid wildmat"},
		{"!local.* 20261201 000000", "501 Invalid wildmat"},
		{"local.[a-z]* 20261201 000000", "501 Invalid wildmat"},
		{"local.*,,other.* 20261201 000000", "501 Invalid wildmat"},
		{"*", "501 Invalid date or time"},
		{"20261201 000000", "501 Invalid date or time"},
		{"* 20261201", "501 Invalid date or time"},
		{"* 20261301 000000", "501 Invalid date or time"},
		{"* 20261201 000000 UTC", "501 Invalid date or time"},
		// The distributions of RFC 977 are gone.
		{"* 20261201 000000 GMT <local>", "501 Invalid date or time"},
	} {
		c.write("NEWNEWS " + test.args + "\r\n")
		c.expectLine(test.want)
	}
	expectLines(t, c.doBlock("NEWNEWS * 20261201 000000 GMT", newnewsReply))
}

// NEWNEWS lists an article only while the reader can retrieve it: not once
// it is withdrawn, expired or overwritten, and not a Message-ID that is in
// history without an article.
func TestNewnewsListsOnlyRetrievableArticles(t *testing.T) {
	s, arrive := newnewsSite(t)
	ctx := context.Background()
	at := newgroupsNow.Add(-time.Hour)
	const (
		overwritten = "<overwritten@example.net>"
		withdrawn   = "<withdrawn@example.net>"
		expired     = "<expired@example.net>"
		bodyless    = "<bodyless@example.net>"
		kept        = "<kept@example.net>"
	)
	arrive(at, overwritten, carriedGroup)
	// Fill the test site's buffer of 1 MiB, so that it wraps.
	for i := range 1<<20/maxArticleBytes + 10 {
		s.file(fmt.Sprintf("<filler-%d@example.net>", i), hiddenGroup, strings.Repeat(strings.Repeat("x", 78)+"\r\n", maxArticleBytes/80-6))
	}
	arrive(at, withdrawn, carriedGroup)
	arrive(at, expired, carriedGroup)
	arrive(at, kept, carriedGroup)
	if err := s.history.Record(ctx, metadata.Article{History: metadata.History{MessageID: bodyless, PostedAt: at, ArrivedAt: at}}, "",
		func(f *metadata.Filing) error { return f.Withdraw(withdrawn) }); err != nil {
		t.Fatal(err)
	}
	entry, err := s.history.Lookup(ctx, expired)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.history.VisitBufferReferences(ctx, entry.Body.Token.BufferID, func(ref metadata.BufferReference) error {
		if ref.MessageID != expired {
			return nil
		}
		_, err := s.history.ClearBodyReferences(ctx, []metadata.BufferReference{ref})
		return err
	}); err != nil {
		t.Fatal(err)
	}

	c := s.reader()
	for _, id := range []string{overwritten, withdrawn, expired, bodyless} {
		c.do("STAT "+id, 430)
	}
	c.do("STAT "+kept, 223)
	expectLines(t, c.doBlock("NEWNEWS * 19700101 000000 GMT", newnewsReply), kept)
}

// A client that reads its long list slowly keeps no read transaction open:
// meanwhile articles are filed, and a sync copies the whole log into the
// database, which an open read would hold back.
func TestNewnewsToASlowClientHoldsNothingUp(t *testing.T) {
	s := newTestSite(t, nntp.ReaderRole, siteOptions{})
	ctx := context.Background()
	const articles = 120 // More than a write buffer of Message-IDs.
	id := func(i int) string { return fmt.Sprintf("<%s-%d@example.net>", strings.Repeat("long", 10), i) }
	for i := range articles {
		s.file(id(i), carriedGroup, "body\r\n")
	}
	c := s.reader()
	c.write("NEWNEWS * 19700101 000000 GMT\r\n")
	c.expectLine(newnewsReply)
	if line := c.line(); line != id(articles-1) {
		t.Fatalf("first Message-ID %q, want %q", line, id(articles-1))
	}

	// The service now waits for the client to read on.
	s.file("<meanwhile@example.net>", carriedGroup, "body\r\n")
	if err := s.history.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if s.history.CheckpointPending() {
		t.Fatal("the waiting NEWNEWS held back the checkpoint")
	}
	s.reader().do("STAT <meanwhile@example.net>", 223)

	// The article filed meanwhile is not part of the running list.
	rest := c.block()
	if len(rest) != articles-1 || rest[len(rest)-1] != id(0) {
		t.Fatalf("%d more Message-IDs, want %d up to %s", len(rest), articles-1, id(0))
	}
}
