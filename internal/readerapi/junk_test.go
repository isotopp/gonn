package readerapi_test

import (
	"net/url"
	"strings"
	"testing"

	"gonn/internal/groups"
	"gonn/internal/readerapi"
)

// The web newsreader shows junk only to an account whose pattern names it: in
// the list of groups, as a menu, by Message-ID, in searches and in threads.
func TestWhoReadsJunkInTheWebNewsreader(t *testing.T) {
	testSearch(t, func(t *testing.T, s *searcher) {
		s.article("<tea@example.net>", "local.talk", "Tea", "")
		s.article("<spam@example.net>", groups.Junk, "Re: Tea", "<tea@example.net>")
		s.settle()
		s.settings.Junk = true
		for pattern, sees := range map[string]bool{"*": false, "*,!junk": false, "*,junk": true} {
			s.see(pattern)
			if list := s.expect(200, "", "GET", readerapi.Prefix+"groups?all=1", "", s.cookie).body; strings.Contains(list, `"junk"`) != sees || !strings.Contains(list, "local.talk") {
				t.Errorf("%q: the groups are %s", pattern, list)
			}
			status, code := 200, ""
			if !sees {
				status, code = 404, "not_found"
			}
			s.expect(status, code, "GET", menuPath(groups.Junk, ""), "", s.cookie)
			s.expect(status, code, "GET", readerapi.Prefix+"groups/junk/articles/1", "", s.cookie)
			s.expect(status, code, "GET", readerapi.Prefix+"groups/junk/articles/1/thread", "", s.cookie)

			found, thread := "tea", "tea"
			if sees {
				found, thread = "spam tea", "tea .spam"
			}
			if got := s.search("subject", "tea").ids(); got != found {
				t.Errorf("%q: the search finds %q; want %q", pattern, got, found)
			}
			s.expect(status, code, "GET", readerapi.Prefix+"articles/"+url.PathEscape("<spam@example.net>"), "", s.cookie)
			if got := s.thread(1).outline(); got != thread {
				t.Errorf("%q: the thread is %q; want %q", pattern, got, thread)
			}
		}
	})
}
