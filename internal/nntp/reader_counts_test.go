package nntp_test

import (
	"strings"
	"testing"

	"gonn/internal/nntp"
)

const countsReply = "215 List of newsgroups follows"

// LIST COUNTS of RFC 6048 §2.2: for each group the reader may select,
// name, high and low water marks, estimated count and LIST ACTIVE status
// (RFC 3977 §7.6.3), separated by single spaces. An empty group has a low
// water mark one above its high water mark and a count of zero (RFC 3977
// §6.1.1.2).
func TestReaderListCounts(t *testing.T) {
	s := newTestSite(t, nntp.ReaderRole, siteOptions{})
	s.file("<one@example.net>", carriedGroup, "one\r\n")
	s.file("<two@example.net>", carriedGroup+","+hiddenGroup, "two\r\n")
	s.file("<three@example.net>", carriedGroup, "three\r\n")
	// Four and five withdraw one and three: the group holds 2, 4 and 5.
	s.fileSuperseding("<four@example.net>", "<one@example.net>", carriedGroup)
	s.fileSuperseding("<five@example.net>", "<three@example.net>", carriedGroup)
	c := s.reader()

	carried := carriedGroup + " 5 2 3 y"
	empty := emptyGroup + " 0 1 0 y"
	moderated := moderatedGroup + " 0 1 0 n"
	expectLines(t, c.doBlock("LIST COUNTS", countsReply), carried, empty, moderated)
	expectLines(t, c.doBlock("list counts", countsReply), carried, empty, moderated)
	for _, line := range c.doBlock("LIST COUNTS", countsReply) {
		if strings.ContainsRune(line, '\t') || len(strings.Split(line, " ")) != 5 {
			t.Fatalf("LIST COUNTS line %q is not five fields with single spaces", line)
		}
	}

	// The wildmat (RFC 3977 §4.2) limits the groups; the hidden group
	// stays out even when named.
	expectLines(t, c.doBlock("LIST COUNTS local.*,!local.e*", countsReply), carried, moderated)
	expectLines(t, c.doBlock("LIST COUNTS *,!local.*,local.carri?d", countsReply), carried)
	expectLines(t, c.doBlock("LIST COUNTS "+hiddenGroup, countsReply))
	expectLines(t, c.doBlock("LIST COUNTS other.*", countsReply))
	for _, wildmat := range []string{"local.*,,local.carried", "!local.*", "local.[a-z]*", "a!b", "local.\xff"} {
		c.write("LIST COUNTS " + wildmat + "\r\n")
		c.expectLine("501 Invalid wildmat")
	}
}

// The numbers of LIST COUNTS are those of GROUP (RFC 6048 §2.2), in the
// order high, low, count where GROUP's 211 gives count, low, high.
func TestReaderListCountsAgreesWithGROUP(t *testing.T) {
	s := newTestSite(t, nntp.ReaderRole, siteOptions{})
	s.file("<one@example.net>", carriedGroup, "one\r\n")
	s.file("<two@example.net>", carriedGroup, "two\r\n")
	s.fileSuperseding("<three@example.net>", "<one@example.net>", carriedGroup)
	c := s.reader()
	for _, group := range []string{carriedGroup, emptyGroup, moderatedGroup} {
		fields := strings.Split(c.do("GROUP "+group, 211), " ")
		count, low, high := fields[1], fields[2], fields[3]
		lines := c.doBlock("LIST COUNTS "+group, countsReply)
		if len(lines) != 1 {
			t.Fatalf("LIST COUNTS %s = %q, want one line", group, lines)
		}
		counts := strings.Split(lines[0], " ")
		if counts[0] != group || counts[1] != high || counts[2] != low || counts[3] != count {
			t.Fatalf("LIST COUNTS %q disagrees with GROUP %q", lines[0], fields)
		}
	}
}
