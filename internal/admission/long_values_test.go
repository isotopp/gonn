package admission_test

import (
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/controlkeys"
)

// What an article says can be as long as the article. The log has the start of it.
func TestLongValuesOfArticlesAreCutInTheLog(t *testing.T) {
	const size = 120 << 10
	long := strings.Repeat("x", size)
	digits := "#" + strings.Repeat("1", size)
	name := "local." + strings.Repeat("x", 490) // The longest name a group can have.
	checkgroups := func(control string, headers ...string) func(*reviewSite) {
		return func(s *reviewSite) {
			s.acceptControl("<long@example.net>", control, headers, "local.a\tA\r\n")
		}
	}
	for what, test := range map[string]struct {
		verdict *controlkeys.Verdict
		send    func(*reviewSite)
		line    string
	}{
		"invalid scope":  {nil, checkgroups("checkgroups $" + long), "checkgroups not read, not listed"},
		"invalid serial": {nil, checkgroups("checkgroups local " + digits + "x"), "checkgroups not read, not listed"},
		"transfer encoding": {nil, checkgroups("checkgroups local", "Content-Type: application/news-checkgroups",
			"Content-Transfer-Encoding: "+long), "checkgroups not read, not listed"},
		"media type": {nil, checkgroups("checkgroups local", "Content-Type: multipart/mixed; ="+long),
			"checkgroups not read, not listed"},
		"header of a part": {nil, func(s *reviewSite) {
			s.acceptControl("<long@example.net>", "checkgroups local", []string{`Content-Type: multipart/mixed; boundary="b"`},
				lines("--b", long, "", "local.a\tA", "--b--"))
		}, "checkgroups not read, not listed"},
		"scope of a forged message": {&forged, checkgroups("checkgroups local" + different(900, " ", strings.Repeat("y", 100))),
			"group control message with a bad signature, not listed"},
		"serial and scope of an old message": {nil, func(s *reviewSite) {
			scope := "checkgroups local" + different(900, " ", strings.Repeat("y", 100))
			s.acceptCheckgroups("<new@example.net>", scope+" "+digits+"2", time.Unix(1740000000, 0), "local.a\tA\r\n")
			s.review("<new@example.net>", true)
			s.acceptCheckgroups("<long@example.net>", scope+" "+digits+"1", time.Unix(1740000000, 0), "local.a\tA\r\n")
		}, "checkgroups older than the applied one, not listed"},
		"name in the body": {nil, func(s *reviewSite) {
			s.acceptControl("<long@example.net>", "newgroup "+name, nil, lines("For your newsgroups file:", long+"\tA test"))
		}, "newgroup description not used"},
	} {
		t.Run(what, func(t *testing.T) {
			logged := captureLog(t)
			s := newReviewSite(t, 10)
			if test.verdict != nil {
				s, _ = newCheckedSite(t, *test.verdict)
			}
			test.send(s)
			if logged.count(test.line) != 1 {
				t.Errorf("want one line %q", test.line)
			}
			for line := range strings.Lines(logged.String()) {
				// Three values at most, and the words around them.
				if len(line) > 800 {
					t.Errorf("a line of %d bytes: %.300s", len(line), line)
				}
			}
		})
	}
}
