package readerapi_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/readerapi"
)

// The web newsreader shows junk and spam only to an account whose pattern names
// them: in the list of groups, as a menu, by Message-ID, in searches and in threads.
func TestWhoReadsAnOwnGroupInTheWebNewsreader(t *testing.T) {
	for _, own := range []string{groups.Junk, groups.Spam} {
		t.Run(own, func(t *testing.T) { whoReadsInTheWebNewsreader(t, own) })
	}
}

func whoReadsInTheWebNewsreader(t *testing.T, own string) {
	testSearch(t, func(t *testing.T, s *searcher) {
		s.article("<tea@example.net>", "local.talk", "Tea", "")
		s.article("<spam@example.net>", own, "Re: Tea", "<tea@example.net>")
		s.settle()
		s.settings.Junk = true
		for pattern, sees := range map[string]bool{"*": false, "*,!" + own: false, "*," + own: true} {
			s.see(pattern)
			if list := s.expect(200, "", "GET", readerapi.Prefix+"groups?all=1", "", s.cookie).body; strings.Contains(list, `"`+own+`"`) != sees || !strings.Contains(list, "local.talk") {
				t.Errorf("%q: the groups are %s", pattern, list)
			}
			status, code := 200, ""
			if !sees {
				status, code = 404, "not_found"
			}
			s.expect(status, code, "GET", menuPath(own, ""), "", s.cookie)
			s.expect(status, code, "GET", readerapi.Prefix+"groups/"+own+"/articles/1", "", s.cookie)
			s.expect(status, code, "GET", readerapi.Prefix+"groups/"+own+"/articles/1/thread", "", s.cookie)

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
