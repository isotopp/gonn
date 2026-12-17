package nntp_test

import (
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"gonn/internal/nntp"
	"gonn/internal/postlimit"
)

// postLimitSite is a reader site whose posts and limits follow one test
// clock, which stands still unless the test moves it.
type postLimitSite struct {
	*testSite
	at    time.Time
	posts int
}

func newPostLimitSite(t *testing.T, limits postlimit.Limits) *postLimitSite {
	t.Helper()
	s := &postLimitSite{at: time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)}
	now := func() time.Time { return s.at }
	s.testSite = newTestSite(t, nntp.ReaderRole, siteOptions{now: now, posts: postlimit.New(now)})
	s.settings.PostLimits = limits
	s.access.Publish(s.settings)
	return s
}

// post posts a new article to newsgroups on c and returns the reply.
func (s *postLimitSite) post(c *client, newsgroups string) string {
	s.t.Helper()
	s.posts++
	c.do("POST", 340)
	c.write(wire(fmt.Sprintf("From: Reader <reader@example.net>\r\nNewsgroups: %s\r\nSubject: Post\r\n"+
		"Message-ID: <limit-%d@example.net>\r\n\r\nposted\r\n", newsgroups, s.posts)))
	return c.line()
}

func (s *postLimitSite) accepted(c *client) {
	s.t.Helper()
	if reply := s.post(c, carriedGroup); !strings.HasPrefix(reply, "240 ") {
		s.t.Fatalf("post %d: %q; want 240", s.posts, reply)
	}
}

func (s *postLimitSite) refused(c *client, want string) {
	s.t.Helper()
	if reply := s.post(c, carriedGroup); reply != want {
		s.t.Fatalf("post %d: %q; want %q", s.posts, reply, want)
	}
	if s.filed(fmt.Sprintf("<limit-%d@example.net>", s.posts)) {
		s.t.Fatalf("post %d over the limit was filed", s.posts)
	}
}

// The limit counts an account's posts over all its sessions (US-06).
func TestPostLimitCountsTheAccountsSessionsTogether(t *testing.T) {
	t.Parallel()
	s := newPostLimitSite(t, postlimit.Limits{Posts: 2})
	first, second := s.reader(), s.reader()
	s.accepted(first)
	s.at = s.at.Add(20 * time.Minute)
	s.accepted(second)
	over := "441 Posting failed: posts per hour are limited to 2; the next is possible at 2026-12-14 13:00:00 UTC"
	s.refused(first, over)
	s.refused(second, over)
	if got := s.admission.Counters().PostsOverLimit; got != [postlimit.Kinds]int64{postlimit.Posts: 2} {
		t.Errorf("refusals counted as %v; want 2 over the limit for all posts", got)
	}
	s.at = s.at.Add(40 * time.Minute)
	s.accepted(second)
	s.refused(first, "441 Posting failed: posts per hour are limited to 2; the next is possible at 2026-12-14 13:20:00 UTC")
}

// A post that the other checks refuse gives its slot back.
func TestARefusedPostDoesNotCount(t *testing.T) {
	t.Parallel()
	s := newPostLimitSite(t, postlimit.Limits{Posts: 1})
	c := s.reader()
	for _, group := range []string{hiddenGroup, "local.unknown", "not a group"} {
		if reply := s.post(c, group); !strings.HasPrefix(reply, "441 Posting failed: ") || strings.Contains(reply, "per hour") {
			t.Fatalf("post to %s: %q; want a refusal for the group", group, reply)
		}
	}
	s.accepted(c)
	if reply := s.post(c, carriedGroup); !strings.Contains(reply, "limited to 1;") {
		t.Fatalf("second post: %q; want it over the limit", reply)
	}
}

// An account's own limit replaces the site's, higher, lower or none, and
// a change applies to an open session at once.
func TestAnAccountsOwnPostLimitReplacesTheSites(t *testing.T) {
	t.Parallel()
	s := newPostLimitSite(t, postlimit.Limits{Posts: 2})
	c := s.reader()
	limit := func(own *int) {
		account := s.settings.Accounts[readerUser]
		account.PostsPerHour = own
		readers := maps.Clone(s.settings.Accounts)
		readers[readerUser] = account
		s.settings.Accounts = readers
		s.access.Publish(s.settings)
	}
	over := func(n int) string {
		return fmt.Sprintf("441 Posting failed: posts per hour are limited to %d; the next is possible at 2026-12-14 13:00:00 UTC", n)
	}
	s.accepted(c)
	limit(new(1))
	s.refused(c, over(1))
	limit(new(3))
	s.accepted(c)
	s.accepted(c)
	s.refused(c, over(3))
	limit(new(0))
	s.accepted(c)
	limit(nil)
	s.refused(c, over(2))

	// So does a change of the site's limit.
	s.settings.PostLimits.Posts = 4
	s.access.Publish(s.settings)
	s.accepted(c)
	s.refused(c, over(4))
}
