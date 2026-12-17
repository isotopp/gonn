package nntp_test

import (
	"strings"
	"testing"

	"gonn/internal/nntp"
)

// A post with Approved is accepted from an account that moderates every
// moderated group it names (US-02, RFC 5537 §3.5 step 7). A refused one is
// neither filed nor queued.
func TestReaderPostWithApproved(t *testing.T) {
	const second = "local.second"
	const prohibited = "posting is prohibited in one or more destinations"
	const noMail = "this site does not send mail to moderators"
	const unmoderated = "Approved is only allowed in a post to a moderated group"
	s := newTestSite(t, nntp.ReaderRole, siteOptions{})
	if _, err := s.admission.SetGroup([]string{second, "true"}, true); err != nil {
		t.Fatal(err)
	}
	c := s.reader()
	for name, test := range map[string]struct {
		moderates  string
		newsgroups string
		approved   string
		refusal    string
	}{
		"match":                         {moderatedGroup, moderatedGroup, "Approved: The Mod <mod@example.net>\r\n", ""},
		"pattern, two moderated groups": {"local.*", moderatedGroup + "," + second, "Approved: a@example.net, b@example.net\r\n", ""},
		"crosspost with an unmoderated": {moderatedGroup, carriedGroup + "," + moderatedGroup, "Approved: mod@example.net\r\n", ""},
		"partial match, second group":   {moderatedGroup, moderatedGroup + "," + second, "Approved: mod@example.net\r\n", "you do not moderate " + second},
		"partial match, first group":    {second, carriedGroup + "," + moderatedGroup + "," + second, "Approved: mod@example.net\r\n", "you do not moderate " + moderatedGroup},
		"excluded group":                {"local.*,!" + second, second, "Approved: mod@example.net\r\n", "you do not moderate " + second},
		"account without the list":      {"", moderatedGroup, "Approved: mod@example.net\r\n", "you do not moderate " + moderatedGroup},
		"no moderated group":            {"local.*", carriedGroup, "Approved: mod@example.net\r\n", unmoderated},
		"no moderated group, no list":   {"", carriedGroup, "Approved: mod@example.net\r\n", unmoderated},
		"empty field":                   {"local.*", moderatedGroup, "Approved: \r\n", "invalid Approved header"},
		"not a mailbox list":            {"local.*", moderatedGroup, "Approved: yes\r\n", "invalid Approved header"},
		"two fields":                    {"local.*", moderatedGroup, "Approved: a@example.net\r\nApproved: b@example.net\r\n", "duplicate Approved header"},
		"moderated group not allowed":   {"local.*", moderatedGroup + "," + hiddenGroup, "Approved: mod@example.net\r\n", prohibited},
		"moderator without Approved":    {"local.*", moderatedGroup, "", noMail},
		"reader without Approved":       {"", carriedGroup + "," + moderatedGroup, "", noMail},
		"neither":                       {"", carriedGroup, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			settings := s.settings
			settings.Accounts = withModerates(t, fixtures.readers, readerUser, test.moderates)
			s.access.Publish(settings)

			id := "<" + strings.NewReplacer(" ", "-", ",", "").Replace(name) + "@example.net>"
			queued := len(s.delivery.list())
			c.do("POST", 340)
			c.write(wire("From: Reader <reader@example.net>\r\nNewsgroups: " + test.newsgroups + "\r\nSubject: Post\r\n" +
				test.approved + "Message-ID: " + id + "\r\n\r\nText\r\n"))
			accepted := test.refusal == ""
			if accepted {
				c.expectLine("240 Article received " + id)
			} else {
				c.expectLine("441 Posting failed: " + test.refusal)
			}
			if s.filed(id) != accepted || (len(s.delivery.list()) > queued) != accepted {
				t.Errorf("filed %v, queued %q; want accepted %v", s.filed(id), s.delivery.list(), accepted)
			}
			if accepted && test.approved != "" {
				c.write("HEAD " + id + "\r\n")
				c.expect(221)
				if head := strings.Join(c.block(), "\r\n") + "\r\n"; !strings.Contains(head, test.approved) {
					t.Errorf("stored article lost %q:\n%s", test.approved, head)
				}
			}
		})
	}
}
