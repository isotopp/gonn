package nntp_test

import (
	"strings"
	"testing"
	"time"

	"gonn/internal/nntp"
)

// RFC 5537 section 3.6 step 2: an article dated more than 24 hours after
// its arrival is refused before it is filed, 437 to IHAVE and 439 to
// TAKETHIS, and counted as rejected. Exactly 24 hours ahead is accepted.
// CHECK cannot see the date and wants the article.
func TestTransitRefusesArticlesDatedMoreThanADayAhead(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	s := newTestSite(t, nntp.TransitRole, siteOptions{now: func() time.Time { return now }})
	c := s.feed()
	dated := func(id string, ahead time.Duration) string {
		headers, body, _ := strings.Cut(feedArticle(id, carriedGroup, "dated\r\n"), "\r\n\r\n")
		return headers + "\r\nInjection-Date: " + now.Add(ahead).Format(time.RFC1123Z) + "\r\n\r\n" + body
	}
	const day = 24 * time.Hour
	const viaIHAVE, viaTAKETHIS = "<ihave-future@example.net>", "<takethis-future@example.net>"
	c.do("IHAVE "+viaIHAVE, 335)
	c.write(wire(dated(viaIHAVE, day+time.Second)))
	c.expectLine("437 Article rejected: article date is more than 24 hours in the future")
	c.do("CHECK "+viaTAKETHIS, 238)
	wait := c.writeAsync("TAKETHIS " + viaTAKETHIS + "\r\n" + wire(dated(viaTAKETHIS, day+time.Second)))
	c.expectLine("439 " + viaTAKETHIS)
	if err := wait(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{viaIHAVE, viaTAKETHIS} {
		if s.stored(id) {
			t.Fatalf("%s is dated in the future but was filed", id)
		}
	}
	if got := s.admission.Counters().Rejected; got != 2 {
		t.Fatalf("rejected transfers = %d, want 2", got)
	}

	const dayIHAVE, dayTAKETHIS = "<ihave-day@example.net>", "<takethis-day@example.net>"
	c.do("IHAVE "+dayIHAVE, 335)
	c.write(wire(dated(dayIHAVE, day)))
	c.expect(235)
	wait = c.writeAsync("TAKETHIS " + dayTAKETHIS + "\r\n" + wire(dated(dayTAKETHIS, day)))
	c.expectLine("239 " + dayTAKETHIS)
	if err := wait(); err != nil {
		t.Fatal(err)
	}
}
