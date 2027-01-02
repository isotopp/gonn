package nntp_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/postlimit"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spamhits"
	"github.com/isotopp/gonn/internal/spamrules"
	"github.com/isotopp/gonn/internal/submission"
	"github.com/isotopp/gonn/internal/submission/submissiontest"
)

const (
	repeatedText = "Come to the summer party of the club on Saturday, and bring some cake.\r\n"

	textRepeated = "441 Posting failed: the same text was posted too often"
	noBinaries   = "441 Posting failed: binaries are not accepted in one or more of the groups"
	postUnwanted = "441 Posting failed: this site does not accept the post"
)

// postFilter is a filter that drops what is in more than two articles, binaries,
// and what the rules say.
func postFilter(t *testing.T, change func(*spamfilter.Settings), rules ...spamrules.Rule) *spamfilter.Filter {
	t.Helper()
	settings := spamfilter.DefaultSettings()
	settings.Body, settings.BodyLimit, settings.Binary = spamfilter.Drop, 2, spamfilter.Drop
	if change != nil {
		change(&settings)
	}
	filter := spamfilter.New(settings)
	var set spamrules.Rules
	for _, rule := range rules {
		var err error
		if set, err = set.Put(rule); err != nil {
			t.Fatal(err)
		}
	}
	filter.PublishRules(set)
	return filter
}

// ownPost is a post with this Message-ID, and fields besides the usual ones.
func ownPost(id, newsgroups, fields, body string) string {
	return strings.TrimSuffix(groupPost(id, newsgroups, fields), "Text\r\n") + body
}

func received(id string) string { return "240 Article received " + id }

// submits posts and checks the reply.
func (c *client) submits(want, raw string) {
	c.t.Helper()
	if got := c.submit(raw); got != want {
		c.t.Errorf("reply %q; want %q", got, want)
	}
}

// A post that a check or a rule would drop is refused with a reason, and leaves
// nothing: no copy, no Message-ID in history, no place in the hour of the account.
// The corrected post can have the same Message-ID.
func TestPostsThatTheSpamFilterRefuses(t *testing.T) {
	t.Parallel()
	rule := spamrules.Rule{Name: "secret-name", Field: spamrules.Subject, Pattern: "casino", Action: spamrules.Drop}
	s := newTestSite(t, siteOptions{spamBuffer: true, spam: postFilter(t, nil, rule)})
	s.settings.PostLimits = postlimit.Limits{Posts: 3}
	s.access.Publish(s.settings)
	s.file("<peer@example.net>", carriedGroup, repeatedText)
	c := s.reader()
	c.submits(received("<1@example.net>"), ownPost("<1@example.net>", carriedGroup, "", repeatedText))
	const id = "<refused@example.net>"
	for range 3 {
		c.submits(textRepeated, ownPost(id, carriedGroup, "", repeatedText))
		c.submits(noBinaries, ownPost(id, carriedGroup, "", yEncBody))
		c.submits(postUnwanted, strings.Replace(groupPost(id, carriedGroup, ""), "Subject: Post", "Subject: Casino", 1))
	}
	if s.filed(id) || s.stored(id) || len(s.delivery.list()) != 2 {
		t.Errorf("in history %t, stored %t, queued %q", s.filed(id), s.stored(id), s.delivery.list())
	}
	if got := s.admission.Counters(); got.Spam != 0 || got.Accepted != 1 {
		t.Errorf("a post counts as an article of a peer: %+v", got)
	}
	c.submits(received(id), ownPost(id, carriedGroup, "", "Corrected\r\n"))
	c.submits(received("<3@example.net>"), ownPost("<3@example.net>", carriedGroup, "", "The last one of the hour\r\n"))
}

// With report the post goes out, and so does each post if the filter fails.
func TestPostsThatTheSpamFilterReports(t *testing.T) {
	t.Parallel()
	report := postFilter(t, func(s *spamfilter.Settings) { s.Body, s.Binary = spamfilter.Report, spamfilter.Report },
		spamrules.Rule{Name: "all", Field: spamrules.Subject, Pattern: "post"})
	s := newTestSite(t, siteOptions{spam: report})
	c := s.reader()
	for i, body := range []string{repeatedText, repeatedText, repeatedText, repeatedText, yEncBody} {
		id := fmt.Sprintf("<%d@example.net>", i)
		c.submits(received(id), ownPost(id, carriedGroup, "", body))
	}
	if hits := report.RuleHits(); len(hits) != 1 || hits[0].Hits != 5 {
		t.Errorf("hits of the rule: %+v", hits)
	}
}

// Taking back works whatever the filter says of the author, and a replacement with
// a corrected text does not count for the old one.
func TestWithdrawalsAndTheSpamFilter(t *testing.T) {
	t.Parallel()
	filter := postFilter(t, nil)
	s := newTestSite(t, siteOptions{spam: filter})
	c := s.reader()
	c.submits(received("<v0@example.net>"), ownPost("<v0@example.net>", carriedGroup, "", repeatedText))
	for i := 1; i < 5; i++ {
		id := fmt.Sprintf("<v%d@example.net>", i)
		c.submits(received(id), ownPost(id, carriedGroup, fmt.Sprintf("Supersedes: <v%d@example.net>\r\n", i-1), strings.Replace(repeatedText, "cake", fmt.Sprintf("%d cakes", i), 1)))
	}
	rules, err := (spamrules.Rules{}).Put(spamrules.Rule{Name: "reader", Field: spamrules.From, Pattern: "reader@", Action: spamrules.Drop})
	if err != nil {
		t.Fatal(err)
	}
	filter.PublishRules(rules)
	c.submits(postUnwanted, ownPost("<other@example.net>", carriedGroup, "", "Text\r\n"))
	c.submits(received("<cancel@example.net>"), ownPost("<cancel@example.net>", carriedGroup, "Control: cancel <v4@example.net>\r\n", "Cancelled\r\n"))
	if s.stored("<v4@example.net>") {
		t.Error("the cancel did nothing")
	}
}

// An accept rule lets a bot post the same text each time, and such posts do not
// count for others.
func TestAcceptedBotPosts(t *testing.T) {
	t.Parallel()
	s := newTestSite(t, siteOptions{spam: postFilter(t, nil, spamrules.Rule{Name: "bot", Field: spamrules.From, Pattern: "bot@", Action: spamrules.Accept})})
	c := s.reader()
	for i := range 4 {
		id := fmt.Sprintf("<bot%d@example.net>", i)
		c.submits(received(id), strings.Replace(ownPost(id, carriedGroup, "", repeatedText), "reader@", "bot@", 1))
	}
	for i := range 2 {
		id := fmt.Sprintf("<reader%d@example.net>", i)
		c.submits(received(id), ownPost(id, carriedGroup, "", repeatedText))
	}
	c.submits(textRepeated, ownPost("<last@example.net>", carriedGroup, "", repeatedText))
}

// A post to a moderator is checked before the mail, unless all its groups are
// moderated and those are exempt. It does not count, since it comes back.
func TestPostsToModeratorsAndTheSpamFilter(t *testing.T) {
	t.Parallel()
	server := submissiontest.Start(t, submissiontest.Options{})
	// The rule sees what gonn adds to a post that it files. The mail has none of it.
	filter := postFilter(t, nil, spamrules.Rule{Name: "trace", Field: spamrules.Path, Pattern: `!\.POSTED`, Groups: secondGroup, Action: spamrules.Drop})
	s := newForwardSite(t, server, siteOptions{spam: filter})
	s.settings.Accounts = withModerates(t, fixtures.readers, readerUser, "local.*")
	s.access.Publish(s.settings)
	c := s.reader()
	mails := 0
	mailed := func(id, newsgroups, body string) {
		t.Helper()
		mails++
		c.submits(sentToModerator(id), ownPost(id, newsgroups, "", body))
		if got := len(server.Messages()); got != mails {
			t.Errorf("%d mails; want %d", got, mails)
		}
	}
	const both = carriedGroup + "," + moderatedGroup
	mailed("<exempt@example.net>", moderatedGroup, yEncBody)
	c.submits(received("<approved@example.net>"), ownPost("<approved@example.net>", moderatedGroup, "Approved: mod@example.net\r\n", yEncBody))
	c.submits(noBinaries, ownPost("<both@example.net>", both, "", yEncBody))
	c.submits(noBinaries, ownPost("<both@example.net>", both, "Approved: mod@example.net\r\n", yEncBody))
	for i := range 4 {
		mailed(fmt.Sprintf("<%d@example.net>", i), both, repeatedText)
	}
	c.submits(received("<0@example.net>"), ownPost("<0@example.net>", both, "Approved: mod@example.net\r\n", repeatedText))

	settings := spamfilter.DefaultSettings()
	settings.ExemptModerated, settings.Binary = false, spamfilter.Drop
	filter.Publish(settings)
	c.submits(noBinaries, ownPost("<checked@example.net>", moderatedGroup, "", yEncBody))
	c.submits(postUnwanted, ownPost("<checked@example.net>", secondGroup, "", "Text\r\n"))
	c.submits(noBinaries, ownPost("<checked@example.net>", moderatedGroup, "Approved: mod@example.net\r\n", yEncBody))
	if got := len(server.Messages()); got != mails || s.filed("<checked@example.net>") {
		t.Errorf("%d mails; want %d", got, mails)
	}
}

// The list says that a post was forwarded only if the mail server took the mail. A
// post that was not sent leaves no hit, however often the reader tries.
func TestOnlyMailedPostsAreListedAsForwarded(t *testing.T) {
	t.Parallel()
	server := submissiontest.Start(t, submissiontest.Options{Replies: map[submissiontest.Stage]string{submissiontest.RCPT: "550 5.1.1 no"}})
	good := submissiontest.Start(t, submissiontest.Options{})
	settings := spamfilter.DefaultSettings()
	settings.ExemptModerated = false
	filter, hits := spamfilter.New(settings), spamhits.New()
	s := newForwardSite(t, server, siteOptions{spam: filter, spamHits: hits})
	c := s.reader()
	const id = "<post@example.net>"
	ready := s.settings
	for _, test := range []struct {
		name   string
		change func(*reader.Settings)
		reply  string
		listed int
	}{
		{"mail is off", func(s *reader.Settings) { s.Mail = submission.Settings{} }, "441 Posting failed: this site does not send mail to moderators", 0},
		{"the server refuses", func(*reader.Settings) {}, "441 Posting failed: the mail server did not take the post", 0},
		{"mailed", func(s *reader.Settings) { s.Mail.Address, s.PostLimits = good.Address, postlimit.Limits{Moderated: 1} }, sentToModerator(id), 1},
		{"over the limit", func(s *reader.Settings) { s.PostLimits = postlimit.Limits{Moderated: 1} }, "441 Posting failed: posts to moderated groups per hour are limited to 1", 1},
	} {
		changed := ready
		test.change(&changed)
		s.access.Publish(changed)
		for range 2 {
			if got := c.submit(ownPost(id, moderatedGroup, "", yEncBody)); !strings.HasPrefix(got, test.reply) {
				t.Errorf("%s: %q; want %q", test.name, got, test.reply)
			}
			list := hits.Latest(time.Now())
			if len(list) != test.listed || len(list) > 0 && (list[0].Result != spamhits.Forwarded || list[0].MessageID != id || list[0].Account != readerUser) {
				t.Errorf("%s: the list has %+v; want %d hits", test.name, list, test.listed)
			}
			if test.listed == 1 {
				break
			}
		}
	}
}
