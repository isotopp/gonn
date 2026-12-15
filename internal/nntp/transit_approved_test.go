package nntp_test

import (
	"strings"
	"testing"

	"gonn/internal/nntp"
)

// RFC 5537 section 3.7 step 5: an unapproved article to a moderated group
// is refused, 437 to IHAVE and 439 to TAKETHIS, and counted as rejected.
// The approved copy with the same Message-ID is wanted and accepted.
func TestTransitRefusesUnapprovedArticlesInModeratedGroups(t *testing.T) {
	s := newTestSite(t, nntp.TransitRole, siteOptions{})
	c := s.feed()
	const viaIHAVE, viaTAKETHIS = "<ihave-unapproved@example.net>", "<takethis-unapproved@example.net>"
	unapproved := func(id string) string {
		return feedArticle(id, carriedGroup+","+moderatedGroup, "moderated\r\n")
	}
	approved := func(id string) string {
		return strings.Replace(unapproved(id), "\r\n\r\n", "\r\nApproved: mod@example.net\r\n\r\n", 1)
	}
	takethis := func(raw, want string) {
		t.Helper()
		wait := c.writeAsync("TAKETHIS " + viaTAKETHIS + "\r\n" + wire(raw))
		c.expectLine(want + " " + viaTAKETHIS)
		if err := wait(); err != nil {
			t.Fatal(err)
		}
	}

	c.do("IHAVE "+viaIHAVE, 335)
	c.write(wire(unapproved(viaIHAVE)))
	c.expectLine("437 Article rejected: no Approved header for moderated group " + moderatedGroup)
	takethis(unapproved(viaTAKETHIS), "439")
	for _, id := range []string{viaIHAVE, viaTAKETHIS} {
		if s.filed(id) {
			t.Fatalf("%s is unapproved but was filed", id)
		}
	}
	if got := s.admission.Counters().Rejected; got != 2 {
		t.Fatalf("rejected transfers = %d, want 2", got)
	}

	c.do("IHAVE "+viaIHAVE, 335)
	c.write(wire(approved(viaIHAVE)))
	c.expect(235)
	c.do("CHECK "+viaTAKETHIS, 238)
	takethis(approved(viaTAKETHIS), "239")
}
