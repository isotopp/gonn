package nntp_test

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"maps"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/moderators"
	"github.com/isotopp/gonn/internal/postlimit"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/submission"
	"github.com/isotopp/gonn/internal/submission/submissiontest"
)

const (
	// secondGroup is moderated too, with plain submissions.
	secondGroup = "local.second"
	mailFrom    = "news@site.example"

	moderatorOfFirst  = "local-moderated@moderators.example"
	moderatorOfSecond = "second@moderators.example"
)

// newForwardSite is a reader site that mails posts to moderated groups to
// server. The mail's time limit only guards against a hang.
func newForwardSite(t *testing.T, server *submissiontest.Server, options siteOptions) *testSite {
	t.Helper()
	s := newTestSite(t, options)
	if _, err := s.admission.SetGroup([]string{secondGroup, "true", "", "plain"}, true); err != nil {
		t.Fatal(err)
	}
	list, err := moderators.Parse([]byte(secondGroup + ":" + moderatorOfSecond + "\nlocal.*:%s@moderators.example\n"))
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(submissiontest.CA())
	s.settings.Moderators = list
	s.settings.Mail = submission.Settings{
		Address: server.Address, Username: submissiontest.Username, Password: submissiontest.Password,
		From: mailFrom, Timeout: sessionWait, RootCAs: roots,
	}
	s.access.Publish(s.settings)
	return s
}

// submit posts raw and returns the reply.
func (c *client) submit(raw string) string {
	c.t.Helper()
	c.do("POST", 340)
	c.write(wire(raw))
	return c.line()
}

// groupPost is a post with every field a filed post needs.
func groupPost(id, newsgroups, fields string) string {
	return "From: Reader <reader@example.net>\r\nNewsgroups: " + newsgroups + "\r\nSubject: Post\r\nMessage-ID: " + id +
		"\r\n" + fields + "\r\nText\r\n"
}

func sentToModerator(id string) string { return "240 Article sent to the moderator for approval " + id }

// theMail returns the only message the server took.
func theMail(t *testing.T, server *submissiontest.Server) submissiontest.Message {
	t.Helper()
	messages := server.Messages()
	if len(messages) != 1 {
		t.Fatalf("the mail server took %d messages; want 1: %q", len(messages), messages)
	}
	return messages[0]
}

// unwrapped returns the post inside a wrapped mail.
func unwrapped(t *testing.T, text []byte) string {
	t.Helper()
	message, err := mail.ReadMessage(bytes.NewReader(text))
	if err != nil {
		t.Fatalf("%v in\n%s", err, text)
	}
	if got := message.Header.Get("Content-Type"); got != "application/news-transmission; usage=moderate" {
		t.Fatalf("Content-Type %q", got)
	}
	var body bytes.Buffer
	if _, err := body.ReadFrom(base64.NewDecoder(base64.StdEncoding, message.Body)); err != nil {
		t.Fatal(err)
	}
	return body.String()
}

// The post arrives at the moderator byte for byte, with Message-ID and Date
// added and no trace of its injection (RFC 5537 §3.5 steps 5 and 7, §3.5.1).
// Nothing is filed, queued or remembered, so the same Message-ID can come
// back approved.
func TestAPostToAModeratedGroupIsMailedWrapped(t *testing.T) {
	t.Parallel()
	server := submissiontest.Start(t, submissiontest.Options{})
	s := newForwardSite(t, server, siteOptions{})
	s.settings.Accounts = withModerates(t, fixtures.readers, readerUser, moderatedGroup)
	s.access.Publish(s.settings)
	c := s.reader()

	const header = "fROM: Reader <reader@example.net>\r\nNewsgroups: " + moderatedGroup + "\r\nSubject: Gr\xfc\xdfe\r\n\tfolded \r\n" +
		"Cancel-Lock: sha256:poster\r\nX-Own: kept\r\n"
	body := "\r\n.dot\r\n..\r\ntrailing \t \r\n\xff\x80 8-bit\r\n" + strings.Repeat("long ", 400) + "\r\n\r\n"
	id, ok := strings.CutPrefix(c.submit(header+body), sentToModerator(""))
	if !ok || !strings.HasSuffix(id, "@"+pathIdentity+">") {
		t.Fatalf("reply %q; want %q and a Message-ID of the site", id, sentToModerator(""))
	}
	message := theMail(t, server)
	if message.From != mailFrom || message.To != moderatorOfFirst {
		t.Errorf("mailed from %q to %q", message.From, message.To)
	}
	post := unwrapped(t, message.Text)
	added, ok := strings.CutPrefix(post, header)
	added, matched := strings.CutSuffix(added, body)
	lines := strings.Split(added, "\r\n")
	if !ok || !matched || len(lines) != 3 || lines[0] != "Message-ID: "+id || !strings.HasPrefix(lines[1], "Date: ") || lines[2] != "" {
		t.Fatalf("the post arrived as\n%q\nwith %q added; want Message-ID and Date", post, added)
	}
	if s.filed(id) || len(s.delivery.list()) != 0 {
		t.Errorf("filed %v, queued %q; want neither", s.filed(id), s.delivery.list())
	}
	if got := s.admission.Counters(); got.Forwarded != 1 || got.ReaderPosts.Count != 0 {
		t.Errorf("counted %d forwarded, %d timed as filed; want 1 and 0", got.Forwarded, got.ReaderPosts.Count)
	} else if got.Mails.Count != 1 || got.Mails.Sum <= 0 {
		t.Errorf("%d mails took %s; want one", got.Mails.Count, got.Mails.Sum)
	}

	// The poster may send it again, and the moderator approve it.
	if reply := c.submit(post); reply != sentToModerator(id) {
		t.Errorf("second submission: %q", reply)
	}
	approved := strings.Replace(post, "X-Own: kept\r\n", "X-Own: kept\r\nApproved: mod@example.net\r\n", 1)
	if reply := c.submit(approved); reply != "240 Article received "+id {
		t.Errorf("approved article: %q", reply)
	}
	// Once it is here, the Message-ID is taken (RFC 5536 §3.1.3).
	if reply := c.submit(post); reply != "441 Posting failed: Message-ID is already known" {
		t.Errorf("submission of a published article: %q", reply)
	}
	if got := len(server.Messages()); got != 2 {
		t.Errorf("%d mails; want 2", got)
	}
}

// Plain, the post is the mail from the site, named after the poster and
// the site's Path identity, with the poster in Reply-To and X-Original-From
// (ADR 0002 of the moderator-mail-headers epic). It lacks the lines that only mail
// needs. No other line changes, and
// a To field goes in front if the post has none (RFC 5537 §3.5.1). No
// address in it is a recipient.
func TestAPostIsMailedPlain(t *testing.T) {
	t.Parallel()
	const date = "Date: Tue, 15 Dec 2026 10:00:00 +0000\r\n"
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	for _, test := range []struct{ name, fields, mailOnly, to string }{
		{"without To", date + "Path: poster!not-for-mail\r\nInjection-Date: Tue, 15 Dec 2026 10:00:01 +0000\r\n", "", "To: " + moderatorOfSecond + "\r\n"},
		{"with recipients of its own", date + "tO: a@other.example\r\nCc: b@other.example\r\n", "Bcc: c@other.example\r\nResent-To: d@other.example\r\n", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server := submissiontest.Start(t, submissiontest.Options{})
			s := newForwardSite(t, server, siteOptions{now: func() time.Time { return now }})
			const id = "<plain@example.net>"
			post := groupPost(id, secondGroup, test.fields+test.mailOnly) + ".dot\r\ntrailing \r\n"
			if reply := s.reader().submit(post); reply != sentToModerator(id) {
				t.Fatalf("reply %q", reply)
			}
			message := theMail(t, server)
			if message.From != mailFrom || message.To != moderatorOfSecond || message.Parameters != "" {
				t.Errorf("mailed from %q to %q with %q", message.From, message.To, message.Parameters)
			}
			const poster = "From: \"Reader via " + pathIdentity + "\" <" + mailFrom + ">\r\n" +
				"Reply-To: \"Reader\" <reader@example.net>\r\nX-Original-From: \"Reader\" <reader@example.net>\r\n"
			if want := test.to + poster + strings.Replace(strings.TrimPrefix(post, "From: Reader <reader@example.net>\r\n"), test.mailOnly, "", 1); string(message.Text) != want {
				t.Errorf("mail\n%q\nwant\n%q", message.Text, want)
			}
			recipients := 0
			for _, command := range server.Commands() {
				if strings.HasPrefix(command.Line, "RCPT") {
					recipients++
				}
			}
			if recipients != 1 {
				t.Errorf("%d recipients", recipients)
			}
		})
	}
}

// The leftmost moderated group counts for the address and the form (RFC
// 5537 §3.5.1), and the post is not filed in the unmoderated groups.
func TestACrosspostGoesToTheLeftmostModerator(t *testing.T) {
	t.Parallel()
	server := submissiontest.Start(t, submissiontest.Options{})
	s := newForwardSite(t, server, siteOptions{})
	c := s.reader()
	for i, test := range []struct {
		newsgroups, to string
		wrapped        bool
	}{
		{moderatedGroup + "," + carriedGroup, moderatorOfFirst, true},
		{carriedGroup + ", " + moderatedGroup, moderatorOfFirst, true},
		{carriedGroup + "," + secondGroup + "," + moderatedGroup, moderatorOfSecond, false},
		{moderatedGroup + "," + secondGroup, moderatorOfFirst, true},
	} {
		id := fmt.Sprintf("<crosspost-%d@example.net>", i)
		if reply := c.submit(groupPost(id, test.newsgroups, "")); reply != sentToModerator(id) {
			t.Fatalf("%s: %q", test.newsgroups, reply)
		}
		messages := server.Messages()
		message := messages[len(messages)-1]
		if len(messages) != i+1 || message.To != test.to || bytes.Contains(message.Text, []byte("news-transmission")) != test.wrapped {
			t.Errorf("%s: mail %d to %q:\n%s", test.newsgroups, len(messages), message.To, message.Text)
		}
		if s.filed(id) || len(s.delivery.list()) != 0 {
			t.Errorf("%s: filed or queued", test.newsgroups)
		}
	}
}

// A moderated group has status m if its posts can be mailed, else n
// (US-05, RFC 3977 §7.6.3). An open session sees a change at once.
func TestTheStatusSaysWhetherPostsAreForwarded(t *testing.T) {
	t.Parallel()
	s := newForwardSite(t, &submissiontest.Server{Address: "127.0.0.1:1"}, siteOptions{})
	c := s.reader()
	ready := s.settings
	ready.Catalogue = s.admission.Groups()
	onlySecond, err := moderators.Parse([]byte(secondGroup + ":" + moderatorOfSecond + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name          string
		change        func(*reader.Settings)
		first, second string
	}{
		{"mail and an address", func(*reader.Settings) {}, "m", "m"},
		{"no address for one", func(s *reader.Settings) { s.Moderators = onlySecond }, "n", "m"},
		{"no moderators list", func(s *reader.Settings) { s.Moderators = moderators.List{} }, "n", "n"},
		{"mail is off", func(s *reader.Settings) { s.Mail = submission.Settings{} }, "n", "n"},
	} {
		settings := ready
		test.change(&settings)
		s.access.Publish(settings)
		active := []string{carriedGroup + " 0 1 y", emptyGroup + " 0 1 y", moderatedGroup + " 0 1 " + test.first, secondGroup + " 0 1 " + test.second}
		t.Run(test.name, func(t *testing.T) {
			expectLines(t, c.doBlock("LIST ACTIVE", "215 List of newsgroups follows"), active...)
			expectLines(t, c.doBlock("NEWGROUPS 19700101 000000 GMT", "231 List of new newsgroups follows"), active[len(active)-1])
			expectLines(t, c.doBlock("LIST COUNTS "+moderatedGroup, "215 List of newsgroups follows"), moderatedGroup+" 0 1 0 "+test.first)
		})
	}
}

// Each failure gets 441 with its kind, without the server's name or text,
// and is counted at its step (US-04). An attempt counts for the limit,
// also a failed one; a post refused before that does not (US-06).
func TestAFailedSubmissionNamesItsKind(t *testing.T) {
	t.Parallel()
	replies := func(stage submissiontest.Stage, reply string) submissiontest.Options {
		return submissiontest.Options{Replies: map[submissiontest.Stage]string{stage: reply}}
	}
	long := "local." + strings.Repeat("x", 70)
	for _, test := range []struct {
		name    string
		server  submissiontest.Options
		change  func(*reader.Settings)
		group   string
		fields  string
		reply   string
		step    submission.Step
		attempt bool
	}{
		{name: "mail is off", change: func(s *reader.Settings) { s.Mail = submission.Settings{} },
			reply: "this site does not send mail to moderators", step: submission.StepPrepare},
		{name: "no list", change: func(s *reader.Settings) { s.Moderators = moderators.List{} },
			reply: "this site has no moderator address for local.moderated", step: submission.StepPrepare},
		{name: "address too long", group: long,
			reply: "this site has no moderator address for " + long, step: submission.StepPrepare},
		{name: "no greeting", server: submissiontest.Options{Drop: submissiontest.Greeting},
			reply: "the mail server cannot be reached; try again later", step: submission.StepConnect, attempt: true},
		{name: "no TLS", server: submissiontest.Options{NoSTARTTLS: true},
			reply: "the mail server cannot be used; try again later", step: submission.StepTLS, attempt: true},
		{name: "login", change: func(s *reader.Settings) { s.Mail.Password = "wrong" },
			reply: "the mail server cannot be used; try again later", step: submission.StepLogin, attempt: true},
		{name: "recipient", server: replies(submissiontest.RCPT, "550 5.1.1 no secret here"),
			reply: "the mail server did not take the post", step: submission.StepRecipient, attempt: true},
		{name: "text", server: replies(submissiontest.Text, "554 5.6.0 no secret here"),
			reply: "the mail server did not take the post", step: submission.StepMessage, attempt: true},
		{name: "time", server: submissiontest.Options{Hold: submissiontest.Greeting}, change: func(s *reader.Settings) { s.Mail.Timeout = 10 * time.Millisecond },
			reply: "the mail server did not answer in time; try again later", step: submission.StepConnect, attempt: true},
		{name: "8-bit", server: submissiontest.Options{Extensions: []string{"AUTH PLAIN"}}, group: secondGroup, fields: "X-Name: \xfc\r\n",
			reply: "the mail server does not take 8-bit text, and the post has some", step: submission.StepMessage, attempt: true},
		{name: "lost answer", server: submissiontest.Options{Drop: submissiontest.Text},
			reply: "the mail server did not confirm the post; the moderator may have got it", step: submission.StepMessage, attempt: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			s := newForwardSite(t, submissiontest.Start(t, test.server), siteOptions{})
			s.settings.PostLimits = postlimit.Limits{Posts: 1, Moderated: 1}
			if test.change != nil {
				test.change(&s.settings)
			}
			s.access.Publish(s.settings)
			group := test.group
			switch group {
			case "":
				group = moderatedGroup
			case long:
				if _, err := s.admission.SetGroup([]string{long, "true"}, true); err != nil {
					t.Fatal(err)
				}
			}
			c := s.reader()
			const id = "<failed@example.net>"
			if reply := c.submit(groupPost(id, group, test.fields)); reply != "441 Posting failed: "+test.reply {
				t.Errorf("reply %q; want %q", reply, test.reply)
			}
			counted := s.admission.Counters()
			for i, step := range submission.Steps {
				if got := counted.ForwardFailed[i]; (got == 1) != (step == test.step) {
					t.Errorf("%d failures at %s; want one at %s", got, step, test.step)
				}
			}
			if s.filed(id) || counted.Forwarded != 0 {
				t.Errorf("filed %v, forwarded %d", s.filed(id), counted.Forwarded)
			}
			over := strings.Contains(c.submit(groupPost("<next@example.net>", carriedGroup, "")), "per hour are limited")
			if over != test.attempt {
				t.Errorf("the next post is over the limit: %v; want %v", over, test.attempt)
			}
		})
	}
}

// What a filed post is refused for also keeps a post from the moderator
// (US-04), and does not count for the limit.
func TestTheUsualChecksComeBeforeTheMail(t *testing.T) {
	t.Parallel()
	server := submissiontest.Start(t, submissiontest.Options{})
	s := newForwardSite(t, server, siteOptions{})
	s.settings.PostLimits = postlimit.Limits{Posts: 1, Moderated: 1}
	s.access.Publish(s.settings)
	c := s.reader()
	date := func(at time.Time) string { return "Date: " + at.UTC().Format(time.RFC1123Z) + "\r\n" }
	for _, test := range []struct{ name, newsgroups, fields, reply string }{
		{"group not allowed", moderatedGroup + "," + hiddenGroup, "", "posting is prohibited in one or more destinations"},
		{"group not carried", moderatedGroup + ",local.unknown", "", "posting is prohibited in one or more destinations"},
		{"crosspost", moderatedGroup + ",local.a,local.b,local.c,local.d,local.e", "", "post exceeds the crosspost limit"},
		{"old", moderatedGroup, date(time.Now().AddDate(-1, 0, 0)), "article is older than the posting cutoff"},
		{"future", moderatedGroup, date(time.Now().AddDate(0, 0, 3)), "post date is too far in the future"},
		{"too large", moderatedGroup, "X-Long: " + strings.Repeat("x", maxArticleBytes) + "\r\n", "article exceeds the size limit"},
		{"two subjects", moderatedGroup, "Subject: Again\r\n", "expected one Subject header"},
		{"already injected", moderatedGroup, "Injection-Info: other.example\r\n", "post contains an existing injection trace"},
		{"posted path", moderatedGroup, "Path: other.example!.POSTED!not-for-mail\r\n", "post contains an existing injection trace"},
		{"bad path", moderatedGroup, "Path: a b\r\n", "invalid Path tail"},
		{"group control", moderatedGroup, "Control: newgroup local.new\r\n", "expected a cancel or supersede targeting another Message-ID"},
		{"approved", moderatedGroup, "Approved: me@example.net\r\n", "you do not moderate " + moderatedGroup},
	} {
		if reply := c.submit(groupPost("<refused@example.net>", test.newsgroups, test.fields)); reply != "441 Posting failed: "+test.reply {
			t.Errorf("%s: %q; want %q", test.name, reply, test.reply)
		}
	}
	if got := server.Commands(); len(got) != 0 {
		t.Errorf("the mail server was contacted: %v", got)
	}
	if reply := c.submit(groupPost("<accepted@example.net>", moderatedGroup, "")); reply != sentToModerator("<accepted@example.net>") {
		t.Errorf("post after the refusals: %q", reply)
	}
}

// A cancel and a Supersedes without Approved go to the moderator, whoever
// posted the target, and withdraw nothing here (US-04).
func TestAWithdrawalInAModeratedGroupIsForwarded(t *testing.T) {
	t.Parallel()
	server := submissiontest.Start(t, submissiontest.Options{})
	s := newForwardSite(t, server, siteOptions{})
	c := s.reader()
	const target = "<target@example.net>"
	s.file(target, carriedGroup, "Text\r\n")
	for i, field := range []string{"Control: cancel " + target, "Supersedes: " + target} {
		id := fmt.Sprintf("<withdrawal-%d@example.net>", i)
		post := groupPost(id, carriedGroup+","+moderatedGroup, field+"\r\nDate: "+time.Now().UTC().Format(time.RFC1123Z)+"\r\n")
		if reply := c.submit(post); reply != sentToModerator(id) {
			t.Fatalf("%s: %q", field, reply)
		}
		messages := server.Messages()
		if got := unwrapped(t, messages[len(messages)-1].Text); got != post {
			t.Errorf("mailed\n%q\nwant\n%q", got, post)
		}
	}
	c.do("STAT "+target, 223)
}

// A post over the limit for moderated posts sends nothing, also when the
// account has posts left (US-06).
func TestAModeratedPostOverTheLimitSendsNoMail(t *testing.T) {
	t.Parallel()
	server := submissiontest.Start(t, submissiontest.Options{})
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	s := newForwardSite(t, server, siteOptions{now: clock, posts: postlimit.New(clock)})
	s.settings.PostLimits = postlimit.Limits{Posts: 3, Moderated: 2}
	s.access.Publish(s.settings)
	first, second := s.reader(), s.reader()
	for i, c := range []*client{first, second} {
		id := fmt.Sprintf("<within-%d@example.net>", i)
		if reply := c.submit(groupPost(id, moderatedGroup, "")); reply != sentToModerator(id) {
			t.Fatalf("post %d: %q", i, reply)
		}
	}
	const over = "441 Posting failed: posts to moderated groups per hour are limited to 2; the next is possible at 2026-12-15 13:00:00 UTC"
	if reply := first.submit(groupPost("<over@example.net>", moderatedGroup, "")); reply != over {
		t.Errorf("reply %q; want %q", reply, over)
	}
	if got := len(server.Messages()); got != 2 {
		t.Errorf("%d mails; want 2", got)
	}
	// A forwarded post counts for both limits.
	if reply := second.submit(groupPost("<third@example.net>", carriedGroup, "")); !strings.HasPrefix(reply, "240 ") {
		t.Errorf("third post: %q", reply)
	}
	if reply := second.submit(groupPost("<fourth@example.net>", carriedGroup, "")); !strings.Contains(reply, "posts per hour are limited to 3") {
		t.Errorf("fourth post: %q", reply)
	}
}

// While the mail server holds a submission, other posts and the write side
// of the post lock, which reload takes, go through (US-04).
func TestAHangingMailServerHoldsUpNothingElse(t *testing.T) {
	t.Parallel()
	server := submissiontest.Start(t, submissiontest.Options{Hold: submissiontest.Text})
	s := newForwardSite(t, server, siteOptions{})
	waiting, other := s.reader(), s.reader()
	const id = "<held@example.net>"
	waiting.do("POST", 340)
	waiting.write(wire(groupPost(id, moderatedGroup, "")))
	<-server.Reached()

	if reply := other.submit(groupPost("<meanwhile@example.net>", carriedGroup, "")); !strings.HasPrefix(reply, "240 ") {
		t.Fatalf("another post: %q", reply)
	}
	held := make(chan func(), 1)
	go func() {
		if release, err := s.access.HoldPosts(t.Context(), func() error { return nil }); err == nil {
			held <- release
		}
	}()
	select {
	case release := <-held:
		// What changes now does not reach the post on its way.
		settings := s.settings
		settings.Accounts = maps.Clone(settings.Accounts)
		delete(settings.Accounts, readerUser)
		settings.Mail = submission.Settings{}
		s.access.Publish(settings)
		release()
	case <-time.After(sessionWait):
		t.Fatal("the submission holds the post lock")
	}
	server.Release()
	waiting.expectLine(sentToModerator(id))
}

// Closing the service, as a shutdown does, ends a submission at once.
func TestClosingTheServiceEndsASubmission(t *testing.T) {
	t.Parallel()
	server := submissiontest.Start(t, submissiontest.Options{Hold: submissiontest.Text})
	s := newForwardSite(t, server, siteOptions{})
	c := s.reader()
	c.do("POST", 340)
	c.write(wire(groupPost("<cut@example.net>", moderatedGroup, "")))
	<-server.Reached()
	closed := make(chan struct{})
	go func() { s.service.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(closeWait):
		t.Fatal("the service waits for the mail server")
	}
	c.expectClosed()
}

// Nothing is filed for a forwarded post, so it goes out while admission is
// stopped.
func TestForwardingGoesOnWhileAdmissionIsStopped(t *testing.T) {
	t.Parallel()
	state := admissionstate.New(nil)
	server := submissiontest.Start(t, submissiontest.Options{})
	s := newForwardSite(t, server, siteOptions{state: state})
	state.SetLowSpace("test", 0, 0)
	c := s.reader()
	if reply := c.submit(groupPost("<filed@example.net>", carriedGroup, "")); reply != "441 Posting temporarily unavailable" {
		t.Errorf("ordinary post: %q", reply)
	}
	if reply := c.submit(groupPost("<forwarded@example.net>", moderatedGroup, "")); reply != sentToModerator("<forwarded@example.net>") {
		t.Errorf("moderated post: %q", reply)
	}
}

// A post to a moderated group goes out without the sync round a filed post
// waits for.
func TestAForwardedPostWaitsForNoSyncRound(t *testing.T) {
	t.Parallel()
	server := submissiontest.Start(t, submissiontest.Options{})
	s := newForwardSite(t, server, siteOptions{syncNow: func(context.Context) error {
		t.Error("a sync round was asked for")
		return nil
	}})
	if reply := s.reader().submit(groupPost("<no-sync@example.net>", moderatedGroup, "")); reply != sentToModerator("<no-sync@example.net>") {
		t.Errorf("reply %q", reply)
	}
}
