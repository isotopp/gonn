package nntp_test

import (
	"context"
	"testing"
	"time"

	"gonn/internal/admission"
	"gonn/internal/counters"
	"gonn/internal/nntp"
)

// DATE of RFC 3977 §7.1 answers 111 with the time of the clock arrival
// times are taken from, in UTC.
func TestReaderDATE(t *testing.T) {
	clock := time.Date(2026, 3, 4, 5, 6, 7, 890, time.FixedZone("CET", 3600))
	s := newTestSite(t, nntp.ReaderRole, siteOptions{now: func() time.Time { return clock }})
	c := s.reader()
	c.exchange("DATE", "111 20260304040607")
	c.exchange("date", "111 20260304040607")
	clock = clock.Add(24 * time.Hour)
	c.exchange("DATE", "111 20260305040607")
	c.write("DATE now\r\n")
	c.expectLine("501 DATE takes no arguments")
}

// fileSuperseding files a feed article that supersedes another, which
// withdraws the other and leaves a gap in the group's numbers.
func (s *testSite) fileSuperseding(id, target, newsgroups string) {
	s.t.Helper()
	raw := "Supersedes: " + target + "\r\n" + feedArticle(id, newsgroups, "replacement\r\n")
	disposition, err := s.admission.File(context.Background(), admission.Transfer{Peer: feedPeer, Identities: []string{feedIdentity}, PathIdentity: pathIdentity}, id, []byte(raw))
	if disposition != counters.TransferAccepted {
		s.t.Fatalf("file %s: %v, %v", id, disposition, err)
	}
}

// NEXT and LAST of RFC 3977 §6.1.3 and §6.1.4 move the current article to
// the next higher or lower existing article of the selected group.
func TestReaderNEXTAndLAST(t *testing.T) {
	s := newTestSite(t, nntp.ReaderRole, siteOptions{})
	const one, two, three, four = "<one@example.net>", "<two@example.net>", "<three@example.net>", "<four@example.net>"
	s.file(one, carriedGroup, "one\r\n")
	s.file(two, carriedGroup, "two\r\n")
	s.file(three, carriedGroup, "three\r\n")
	// Four supersedes two: the group holds 1, 3 and 4.
	s.fileSuperseding(four, two, carriedGroup)
	c := s.reader()

	// Without a group: 412 (§6.1.3, §6.1.4).
	c.exchange("NEXT", "412 No newsgroup selected")
	c.exchange("LAST", "412 No newsgroup selected")
	c.exchange("STAT", "412 No newsgroup selected")

	// A group without articles has no current article: 420.
	c.do("GROUP "+emptyGroup, 211)
	c.exchange("NEXT", "420 Current article number is invalid")
	c.exchange("LAST", "420 Current article number is invalid")
	c.exchange("STAT", "420 Current article number is invalid")

	c.exchange("GROUP "+carriedGroup, "211 3 1 4 "+carriedGroup)
	// At the first article, LAST answers 422 and the current article stays.
	c.exchange("LAST", "422 No previous article in this group")
	c.exchange("STAT", "223 1 "+one+" Article exists")
	// NEXT skips the withdrawn article 2.
	c.exchange("NEXT", "223 3 "+three+" Article found")
	c.exchange("STAT", "223 3 "+three+" Article exists")
	c.exchange("next", "223 4 "+four+" Article found")
	// At the last article, NEXT answers 421 and the current article stays.
	c.exchange("NEXT", "421 No next article in this group")
	c.exchange("STAT", "223 4 "+four+" Article exists")
	// LAST skips the gap the other way.
	c.exchange("LAST", "223 3 "+three+" Article found")
	c.exchange("last", "223 1 "+one+" Article found")
	c.exchange("STAT", "223 1 "+one+" Article exists")

	// Arguments are a syntax error, and change nothing.
	c.exchange("NEXT 2", "501 NEXT takes no arguments")
	c.exchange("LAST 2", "501 LAST takes no arguments")
	c.exchange("STAT", "223 1 "+one+" Article exists")

	// STAT by number moves the current article; NEXT goes on from there.
	c.do("STAT 3", 223)
	c.exchange("NEXT", "223 4 "+four+" Article found")

	// A failed GROUP keeps the group and the current article.
	c.do("GROUP "+hiddenGroup, 411)
	c.exchange("STAT", "223 4 "+four+" Article exists")
	c.exchange("LAST", "223 3 "+three+" Article found")

	// A current article withdrawn since it was selected still counts as
	// the place to move from (§6.1.3: the highest existing number less
	// than the current one).
	s.fileSuperseding("<five@example.net>", three, carriedGroup)
	c.exchange("LAST", "223 1 "+one+" Article found")
	c.do("STAT 4", 223)
	s.fileSuperseding("<six@example.net>", four, carriedGroup)
	c.exchange("NEXT", "223 5 <five@example.net> Article found")
}

// NEXT and LAST see only the selected group: an article in a group the
// reader may not see is not reached through it.
func TestReaderNEXTStaysInVisibleGroup(t *testing.T) {
	s := newTestSite(t, nntp.ReaderRole, siteOptions{})
	s.file("<hidden@example.net>", hiddenGroup, "hidden\r\n")
	s.file("<one@example.net>", carriedGroup, "one\r\n")
	c := s.reader()
	c.do("GROUP "+hiddenGroup, 411)
	c.exchange("NEXT", "412 No newsgroup selected")
	c.exchange("GROUP "+carriedGroup, "211 1 1 1 "+carriedGroup)
	c.exchange("NEXT", "421 No next article in this group")
	c.exchange("LAST", "422 No previous article in this group")
	c.exchange("STAT", "223 1 <one@example.net> Article exists")
}
