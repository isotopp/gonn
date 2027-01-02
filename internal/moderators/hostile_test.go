package moderators_test

import (
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/moderators"
)

// The time for a mail grows with the size of the post and no faster.
func TestHostilePostsAreMailedInLittleTime(t *testing.T) {
	const size, limit = 1 << 20, 5 * time.Second
	for name, from := range map[string]string{
		"blanks":         `"a` + strings.Repeat(" ", size) + `b" <a@example.org>`,
		"words":          strings.Repeat("a ", size/2) + "<a@example.org>",
		"one long word":  strings.Repeat("a", size) + " <a@example.org>",
		"many addresses": strings.Repeat("a@b.c, ", size/7) + "a@example.org",
	} {
		for _, form := range []groups.Submission{groups.SubmissionPlain, groups.SubmissionWrapped} {
			start := time.Now()
			moderators.Mail(groups.Group{Name: "local.mod", Moderated: true, Submission: form}, "gonn@example.net", "mod@example.net", "news.example.net",
				[]byte("From: "+from+"\r\nSubject: x\r\n\r\nbody\r\n"), textproto.MIMEHeader{"From": {from}, "Subject": {"x"}}, start)
			took := time.Since(start)
			t.Logf("%s, %s: %v", name, form, took)
			if took > limit {
				t.Errorf("%s, %s took %v", name, form, took)
			}
		}
	}
}
