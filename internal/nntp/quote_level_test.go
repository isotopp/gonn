package nntp_test

import (
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/submission/submissiontest"
)

// Readers shorten what they quote. Peers cannot: what they send was posted elsewhere.
func TestOnlyPostsAreRefusedForDeepQuotations(t *testing.T) {
	t.Parallel()
	server := submissiontest.Start(t, submissiontest.Options{})
	s := newForwardSite(t, server, siteOptions{})
	c := s.reader()
	const tooDeep = "441 Posting failed: the post quotes more than 8 levels deep; remove old quotations"
	post := func(id, group, text string) string {
		return strings.TrimSuffix(groupPost(id, group, ""), "Text\r\n") + text
	}
	for _, test := range []struct{ name, id, text, reply string }{
		{"eight levels", "<eight@example.net>", "> > > > > > > > old\r\nnew\r\n", "240 Article received <eight@example.net>"},
		{"an answer to a conflict in Git", "<git@example.net>", "> >>>>>>> main\r\nnew\r\n", "240 Article received <git@example.net>"},
		{"nine levels", "<nine@example.net>", "new\r\n>>>>>>>>> old\r\n", tooDeep},
		{"nine levels with blanks", "<blanks@example.net>", "> > > > > > > > > old\r\nnew\r\n", tooDeep},
	} {
		if reply := c.submit(post(test.id, carriedGroup, test.text)); reply != test.reply {
			t.Errorf("%s: %q; want %q", test.name, reply, test.reply)
		}
		if got, want := s.filed(test.id), test.reply != tooDeep; got != want {
			t.Errorf("%s: filed is %v; want %v", test.name, got, want)
		}
	}
	if reply := c.submit(post("<moderated@example.net>", moderatedGroup, ">>>>>>>>> old\r\n")); reply != tooDeep {
		t.Errorf("to a moderated group: %q; want %q", reply, tooDeep)
	}
	if got := server.Commands(); len(got) != 0 {
		t.Errorf("the mail server was contacted: %v", got)
	}
	s.file("<peer@example.net>", carriedGroup, strings.Repeat(">", 1000)+" old\r\n") // Fails if it is not taken.
}
