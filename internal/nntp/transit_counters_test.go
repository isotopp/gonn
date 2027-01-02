package nntp_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/counters"
)

// decisions are the counters of the articles and of the deferred offers.
type decisions struct {
	accepted, refused, rejected, deferred int64
	inTransfer, stopped, storeError       int64
}

func (s *testSite) decisions() decisions {
	c := s.admission.Counters()
	return decisions{
		accepted: c.Accepted, refused: c.Refused, rejected: c.Rejected, deferred: c.Deferred,
		inTransfer: c.OffersDeferred[counters.OfferInTransfer],
		stopped:    c.OffersDeferred[counters.OfferAdmissionStopped],
		storeError: c.OffersDeferred[counters.OfferStoreError],
	}
}

// since is what was counted after before.
func (d decisions) since(before decisions) decisions {
	return decisions{
		accepted: d.accepted - before.accepted, refused: d.refused - before.refused,
		rejected: d.rejected - before.rejected, deferred: d.deferred - before.deferred,
		inTransfer: d.inTransfer - before.inTransfer, stopped: d.stopped - before.stopped,
		storeError: d.storeError - before.storeError,
	}
}

// offerSite is a site that can be made to defer offers, or to know them.
type offerSite struct {
	*testSite
	state  *admissionstate.Tracker
	lookup error // The error of history lookups.
}

func newOfferSite(t *testing.T) *offerSite {
	s := &offerSite{state: admissionstate.New(nil)}
	s.testSite = newTestSite(t, siteOptions{state: s.state, lookupError: func() error { return s.lookup }})
	return s
}

// The conditions an offer can meet. Each prepares the site for an offer of
// id and returns what ends the condition.
var (
	inTransfer = func(s *offerSite, id string) func() {
		holder := s.feed()
		holder.do("IHAVE "+id, 335)
		return func() {
			holder.write(wire("malformed\r\n"))
			holder.expect(437)
		}
	}
	admissionStopped = func(s *offerSite, _ string) func() {
		s.state.SetLowSpace("test", 0, 0)
		return func() { s.state.ClearLowSpace("test") }
	}
	lookupFails = func(s *offerSite, _ string) func() {
		s.lookup = errors.New("test: read failed")
		return func() { s.lookup = nil }
	}
	known = func(s *offerSite, id string) func() {
		s.file(id, carriedGroup, "known\r\n")
		return func() {}
	}
	unknown = func(*offerSite, string) func() { return func() {} }
)

// An offer that gonn defers counts once by its reason, whichever command
// makes it, and is no decision about an article: also not the good article
// of a TAKETHIS, which gonn has read by then.
func TestDeferredOffersAreCountedByReason(t *testing.T) {
	s := newOfferSite(t)
	take := func(id string) string {
		return "TAKETHIS " + id + "\r\n" + wire(feedArticle(id, carriedGroup, "body\r\n"))
	}
	check := func(id string) string { return "CHECK " + id + "\r\n" }
	ihave := func(id string) string { return "IHAVE " + id + "\r\n" }
	for i, test := range []struct {
		name    string
		prepare func(*offerSite, string) func()
		command func(string) string
		reply   int
		want    decisions
	}{
		{"CHECK in transfer", inTransfer, check, 431, decisions{inTransfer: 1}},
		{"IHAVE in transfer", inTransfer, ihave, 436, decisions{inTransfer: 1}},
		{"TAKETHIS in transfer", inTransfer, take, 439, decisions{inTransfer: 1}},
		{"CHECK while stopped", admissionStopped, check, 431, decisions{stopped: 1}},
		{"IHAVE while stopped", admissionStopped, ihave, 436, decisions{stopped: 1}},
		{"TAKETHIS while stopped", admissionStopped, take, 400, decisions{stopped: 1}},
		{"CHECK with a store error", lookupFails, check, 431, decisions{storeError: 1}},
		{"IHAVE with a store error", lookupFails, ihave, 436, decisions{storeError: 1}},
		{"TAKETHIS with a store error", lookupFails, take, 400, decisions{storeError: 1}},
	} {
		t.Run(test.name, func(t *testing.T) {
			id := fmt.Sprintf("<deferred-%d@example.net>", i)
			end := test.prepare(s, id)
			before := s.decisions()
			c := s.feed()
			c.write(test.command(id))
			c.expect(test.reply)
			if got := s.decisions().since(before); got != test.want {
				t.Errorf("counted %+v, want %+v", got, test.want)
			}
			end()
		})
	}
}

// An article that is too large or badly framed counts as rejected and as
// nothing else, whatever gonn would have said to its offer. With TAKETHIS
// the offer and the article come together, and the peer gets 439.
func TestUnreadableArticlesAreCountedOnceAsRejected(t *testing.T) {
	s := newOfferSite(t)
	ids := 0
	for fault, body := range map[string]string{
		"too large":   strings.Repeat("x", maxArticleBytes) + "\r\n",
		"bad framing": "bo\rdy\r\n",
	} {
		for _, test := range []struct {
			name, way string
			prepare   func(*offerSite, string) func()
			id        string
		}{
			{"unknown", "IHAVE", unknown, ""},
			{"unknown", "TAKETHIS", unknown, ""},
			{"known", "TAKETHIS", known, ""},
			{"in transfer", "TAKETHIS", inTransfer, ""},
			{"admission stopped", "TAKETHIS", admissionStopped, ""},
			{"store error", "TAKETHIS", lookupFails, ""},
			{"Message-ID no article may have", "TAKETHIS", unknown, "<x.y>"},
		} {
			t.Run(fault+", "+test.name+", "+test.way, func(t *testing.T) {
				ids++
				id := test.id
				if id == "" {
					id = fmt.Sprintf("<unread-%d@example.net>", ids)
				}
				end := test.prepare(s, id)
				before := s.decisions()
				transferWays[test.way](s.feed(), id, wire(feedArticle(id, carriedGroup, body)), false)
				if got, want := s.decisions().since(before), (decisions{rejected: 1}); got != want {
					t.Errorf("counted %+v, want %+v", got, want)
				}
				end()
			})
		}
	}
}

// Reader posts are no offers of peers: one that gonn cannot take now is not
// counted, and one with a known Message-ID is still refused.
func TestReaderPostsAreNotCountedAsDeferredOffers(t *testing.T) {
	s := newOfferSite(t)
	const held, repeated = "<held-post@example.net>", "<known-post@example.net>"
	post := func(id string) {
		t.Helper()
		c := s.reader()
		c.do("POST", 340)
		c.write(wire(groupPost(id, carriedGroup, "")))
		c.expect(441)
	}
	for name, prepare := range map[string]func(*offerSite, string) func(){
		"in transfer": inTransfer, "admission stopped": admissionStopped, "store error": lookupFails,
	} {
		end := prepare(s, held)
		before := s.decisions()
		post(held)
		if got := s.decisions().since(before); got != (decisions{}) {
			t.Errorf("%s: a post counted %+v, want nothing", name, got)
		}
		end()
	}
	s.file(repeated, carriedGroup, "known\r\n")
	before := s.decisions()
	post(repeated)
	if got, want := s.decisions().since(before), (decisions{refused: 1}); got != want {
		t.Errorf("a repeated post counted %+v, want %+v", got, want)
	}
}
