package admission_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articles/articlestest"
	"github.com/isotopp/gonn/internal/controlkeys"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/junklist"
	"github.com/isotopp/gonn/internal/storage"
	"github.com/isotopp/gonn/internal/unknowngroups"
)

// junkSite is a transferSite with a metabuf of 128 KiB for own groups.
type junkSite struct {
	*transferSite
	offered *offers
	storage *storage.Manager
	dir     string
}

const junkRules = "  - {name: default, groups: '*', to: default}\n"

// newJunkSite makes a site with these storage rules, and junk switched on.
func newJunkSite(t *testing.T, rules string, change ...func(*admission.Options)) *junkSite {
	t.Helper()
	return newOwnSite(t, []string{groups.Junk}, rules, change...)
}

// newOwnSite is newJunkSite with a metabuf for each of these own groups.
func newOwnSite(t *testing.T, own []string, rules string, change ...func(*admission.Options)) *junkSite {
	t.Helper()
	dir := t.TempDir()
	config := "buffers:\n  - {name: default, size: 1MiB}\n"
	for _, name := range own {
		makeBuffer(t, dir, name, 128<<10)
		config += "  - {name: " + name + ", size: 128KiB}\n"
	}
	config += "rules:\n" + rules
	if err := os.WriteFile(filepath.Join(dir, "storage.yaml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &junkSite{offered: &offers{}, dir: dir}
	change = append([]func(*admission.Options){func(o *admission.Options) {
		o.Articles.Junk = true
		s.storage = o.Storage
	}}, change...)
	s.transferSite = newTransferSiteWith(t, dir, articles.Options{}, s.offered, change...)
	return s
}

// send files an article and checks what becomes of it.
func (s *junkSite) send(newsgroups, id, headers string, want counters.TransferDisposition, filed ...string) {
	s.t.Helper()
	if got, err := s.fileIn(newsgroups, id, s.date("Date", 0)+headers); got != want {
		s.t.Errorf("%s %q: %v, %v; want %v", newsgroups, headers, got, err, want)
	}
	if got := s.filedIn(id); !slices.Equal(got, filed) {
		s.t.Errorf("%s %q is filed in %q; want %q", newsgroups, headers, got, filed)
	}
}

// What names no carried group goes to junk, and nowhere else: no peer is offered
// it, and a control message has no effect.
func TestUnknownGroupsGoToJunk(t *testing.T) {
	s := newJunkSite(t, "  - {name: none, groups: 'alt.*,junk', to: trash}\n"+junkRules)
	const junked, accepted = counters.TransferJunked, counters.TransferAccepted
	s.send("alt.unknown", "<1@x.example>", "", junked, "junk")
	s.send("alt.unknown,sci.unknown", "<2@x.example>", "Approved: a@example.net\r\n", junked, "junk")
	s.send("junk", "<3@x.example>", "", junked, "junk")
	s.send("control.cancel", "<4@x.example>", "Control: cancel <none@x.example>\r\n", junked, "junk")
	s.send("alt.new", "<5@x.example>", "Control: newgroup alt.new\r\n", junked, "junk")
	s.send("alt.new", "<6@x.example>", "Control: rmgroup "+transferGroup+"\r\n", junked, "junk")
	if len(s.offered.newsgroups) != 0 {
		t.Errorf("peers were offered %q", s.offered.newsgroups)
	}
	s.send("sci.unknown,"+transferGroup, "<7@x.example>", "", accepted, transferGroup)
	if len(s.offered.newsgroups) != 1 {
		t.Errorf("peers were offered %q; want the article for a carried group", s.offered.newsgroups)
	}
	if list, err := s.service.ListControls(t.Context(), nil); err != nil || list.Count != 1 || list.Pending[0].Scope != "alt.new" {
		t.Errorf("messages wait for review: %+v, %v; want the newgroup alone", list, err)
	}
	if got := s.service.Counters(); got.Junked != 6 || got.Accepted != 1 || got.Rejected != 0 {
		t.Errorf("%d in junk, %d accepted, %d rejected; want 6, 1 and 0", got.Junked, got.Accepted, got.Rejected)
	}
	if got, _, _ := s.service.OfferTransfer(t.Context(), "<1@x.example>", false); got != counters.TransferRefused {
		t.Errorf("a second offer: %v", got)
	}
}

// Every other check comes first.
func TestJunkTakesOnlyWhatHasNoOtherFault(t *testing.T) {
	s := newJunkSite(t, junkRules, func(o *admission.Options) { o.Articles.MaxBytes = 2000 })
	for i, c := range []struct {
		change func(raw string) string
		want   counters.TransferDisposition
	}{
		{func(raw string) string { return raw }, counters.TransferJunked},
		{func(raw string) string { return strings.Replace(raw, "Subject:", "X-Subject:", 1) }, counters.TransferRejected},
		{func(raw string) string { return strings.Replace(raw, "upstream.example!", "news.example!", 1) }, counters.TransferRefused},
		{func(raw string) string { return raw + strings.Repeat("x", 2000) }, counters.TransferRejected},
		{func(raw string) string {
			return strings.Replace(raw, s.date("Date", 0), s.date("Date", 25*time.Hour), 1)
		}, counters.TransferRejected},
		{func(raw string) string {
			return strings.Replace(raw, s.date("Date", 0), s.date("Date", -91*24*time.Hour), 1)
		}, counters.TransferRejected},
	} {
		id := fmt.Sprintf("<fault%d@x.example>", i)
		if got, err := s.fileRaw(id, c.change(transferArticle("alt.unknown", id, s.date("Date", 0)))); got != c.want {
			t.Errorf("%d: %v, %v; want %v", i, got, err, c.want)
		}
	}
}

// Without the setting, or a place of its own, there is no junk.
func TestNoJunk(t *testing.T) {
	carry := func(o *admission.Options) {
		var err error
		if o.Groups, err = o.Groups.WithGroup(groups.Group{Name: groups.Junk}); err != nil {
			t.Fatal(err)
		}
	}
	for name, site := range map[string]*junkSite{
		"off":         newJunkSite(t, junkRules, func(o *admission.Options) { o.Articles.Junk = false }),
		"a rule":      newJunkSite(t, "  - {name: rest, groups: 'local.*', to: junk}\n"+junkRules),
		"carried":     newJunkSite(t, junkRules, carry),
		"no metabuf":  {transferSite: newTransferSiteWith(t, t.TempDir(), articles.Options{}, &offers{}, func(o *admission.Options) { o.Articles.Junk = true })},
		"carried off": newJunkSite(t, junkRules, carry, func(o *admission.Options) { o.Articles.Junk = false }),
	} {
		if site.service.State().JunkOff() == nil {
			t.Errorf("%s: junk is on", name)
		}
		got, err := site.fileIn("alt.unknown", "<no@x.example>", site.date("Date", 0))
		if got != counters.TransferRejected || err == nil || err.Error() != "article has no carried newsgroup" {
			t.Errorf("%s: %v, %v", name, got, err)
		}
		if strings.HasPrefix(name, "carried") {
			if got, err := site.fileIn("junk", "<ordinary@x.example>", site.date("Date", 0)); got != counters.TransferAccepted {
				t.Errorf("%s: an article for the group: %v, %v", name, got, err)
			}
		}
	}
}

// The setting applies from the next article on.
func TestJunkIsSwitchedWhileTheSiteRuns(t *testing.T) {
	s := newJunkSite(t, junkRules)
	settings := s.service.State().Articles
	for i, on := range []bool{false, true, false} {
		settings.Junk = on
		s.service.PublishArticles(settings)
		want, filed := counters.TransferRejected, []string(nil)
		if on {
			want, filed = counters.TransferJunked, []string{"junk"}
		}
		s.send("alt.unknown", fmt.Sprintf("<switch%d@x.example>", i), "", want, filed...)
	}
}

// A cancel or Supersedes for unknown groups alone works on what is in junk, and
// on nothing else. One for a carried group works on both.
func TestWithdrawalsAndJunk(t *testing.T) {
	s := newJunkSite(t, junkRules)
	const junked, accepted = counters.TransferJunked, counters.TransferAccepted
	gone := func(id string, want bool) {
		t.Helper()
		if got := s.filedIn(id) == nil; got != want {
			t.Errorf("%s is gone: %t; want %t", id, got, want)
		}
	}
	for _, c := range []struct {
		name, header string
		filed        string // Where one for a carried group is filed.
	}{{"cancel", "Control: cancel ", "control.cancel"}, {"supersedes", "Supersedes: ", transferGroup}} {
		id := func(part string) string { return "<" + c.name + "-" + part + "@x.example>" }
		s.send(transferGroup, id("carried"), "", accepted, transferGroup)
		for _, part := range []string{"one", "two", "locked"} {
			lock := ""
			if part == "locked" {
				lock = "Cancel-Lock: sha256:RrKLp7YCQc9T8HmgSbxwIDlnCDWsgy1awqtiDuhedRo=\r\n"
			}
			s.send("alt.unknown", id(part), lock, junked, "junk")
		}
		s.send("alt.unknown", id("a"), c.header+id("carried")+"\r\n", junked, "junk")
		gone(id("carried"), false)
		s.send("alt.unknown", id("b"), c.header+id("one")+"\r\n", junked, "junk")
		gone(id("one"), true)
		s.send(transferGroup, id("c"), c.header+id("two")+"\r\n", accepted, c.filed)
		gone(id("two"), true)
		s.send("alt.unknown", id("d"), c.header+id("locked")+"\r\n", junked, "junk")
		gone(id("locked"), false)
	}
}

// A junk buffer that wraps loses its own oldest articles, and no others.
func TestJunkWrapsAlone(t *testing.T) {
	s := newJunkSite(t, junkRules)
	const carried = "<carried@x.example>"
	s.send(transferGroup, carried, "", counters.TransferAccepted, transferGroup)
	id := func(i int) string { return fmt.Sprintf("<wrap%d@x.example>", i) }
	body := strings.Repeat(strings.Repeat("x", 70)+"\r\n", 140)
	const count = 200 // About 2 MB, twice as much as the other buffer has.
	for i := range count {
		if got, err := s.fileRaw(id(i), transferArticle("alt.unknown", id(i), s.date("Date", 0))+body); got != counters.TransferJunked {
			t.Fatalf("article %d: %v, %v", i, got, err)
		}
	}
	for id, want := range map[string]bool{carried: true, id(0): false, id(count - 1): true} {
		_, found := articlestest.Lookup(t, s.history, id)
		if found == nil {
			t.Fatalf("%s is not in the index", id)
		}
		if raw, err := s.storage.ReadArticle(found.Token); err != nil || (raw != nil) != want {
			t.Errorf("%s is there: %t, %v; want %t", id, raw != nil, err, want)
		}
	}
}

// What the buffer cannot take is rejected as without junk, and never deferred.
func TestJunkThatTakesNothing(t *testing.T) {
	s := newJunkSite(t, junkRules, func(o *admission.Options) { o.Articles.MaxBytes = 1 << 20 })
	refused := func(id, body string) {
		t.Helper()
		got, err := s.fileRaw(id, transferArticle("alt.unknown", id, s.date("Date", 0))+body)
		if got != counters.TransferRejected || err == nil || err.Error() != "article has no carried newsgroup" {
			t.Errorf("%s: %v, %v", id, got, err)
		}
		if known, _ := articlestest.Lookup(t, s.history, id); !known {
			t.Errorf("%s is not in history", id)
		}
	}
	refused("<large@x.example>", strings.Repeat(strings.Repeat("x", 70)+"\r\n", 3000))
	s.send("alt.unknown", "<small@x.example>", "", counters.TransferJunked, "junk")
	// A buffer that is closed fails as one on a broken disk does.
	if err := s.storage.Active().Buffers["junk"].Close(); err != nil {
		t.Fatal(err)
	}
	refused("<closed@x.example>", "")
	if _, err := s.storage.RetireBuffer(t.Context(), []string{"junk"}); err != nil {
		t.Fatal(err)
	}
	refused("<retired@x.example>", "")
	s.send(transferGroup, "<carried@x.example>", "", counters.TransferAccepted, transferGroup)
}

// Nothing adds a group called junk. A site that has one keeps it until the
// operator removes it.
func TestTheNameJunkIsReserved(t *testing.T) {
	s := newJunkSite(t, junkRules)
	if _, err := s.service.SetGroup([]string{"junk", "false"}, true); err == nil {
		t.Error("group add junk")
	}
	if _, err := s.service.ApplyGroups([]string{"add junk\n"}); err == nil {
		t.Error("group apply adds junk")
	}
	s.send(transferGroup, "<newgroup@x.example>", "Control: newgroup junk\r\n", counters.TransferAccepted, "control.newgroup")
	if list, err := s.service.ListControls(t.Context(), nil); err != nil || list.Count != 0 {
		t.Errorf("a newgroup for junk waits for review: %+v, %v", list, err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, "groups.yaml"), []byte("groups:\n  - {name: junk, moderated: false}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if reload, err := s.service.PrepareGroupsReload(); err == nil || !strings.Contains(err.Error(), "junk") {
		t.Errorf("a reload adds junk: %v", err)
		reload.Discard()
	}

	old := newJunkSite(t, junkRules, func(o *admission.Options) {
		var err error
		if o.Groups, err = o.Groups.WithGroup(groups.Group{Name: groups.Junk}); err != nil {
			t.Fatal(err)
		}
	})
	old.send(transferGroup, "<rmgroup@x.example>", "Control: rmgroup junk\r\n", counters.TransferAccepted, "control.rmgroup")
	if list, err := old.service.ListControls(t.Context(), nil); err != nil || list.Count != 0 {
		t.Errorf("an rmgroup for junk waits for review: %+v, %v", list, err)
	}
	if _, err := old.service.DescribeGroup([]string{"junk", "Ours"}); err != nil {
		t.Error(err)
	}
	if _, err := old.service.RemoveGroup([]string{"junk"}); err != nil {
		t.Error(err)
	}
	if err := old.service.State().JunkOff(); err != nil {
		t.Errorf("junk after the group was removed: %v", err)
	}
}

// countUnknown lets a site count unknown groups. It returns a function that lists the counted groups of a site, each
// with its number of articles.
func countUnknown(t *testing.T, o *admission.Options) func() string {
	t.Helper()
	table, err := unknowngroups.Open(t.Context(), o.Controls, o.Now)
	if err != nil {
		t.Fatal(err)
	}
	o.Unknown = table
	return func() string {
		var list []string
		for _, group := range table.Groups() {
			list = append(list, fmt.Sprintf("%s:%d", group.Name, group.Articles))
		}
		return strings.Join(list, " ")
	}
}

// Articles that name no carried group count for the groups they name, with junk
// or without it, and once however many peers offer them.
func TestUnknownGroupsAreCounted(t *testing.T) {
	for _, junk := range []bool{true, false} {
		t.Run(fmt.Sprintf("junk=%v", junk), func(t *testing.T) {
			var counted func() string
			s := newJunkSite(t, junkRules, func(o *admission.Options) {
				o.Articles.Junk = junk
				counted = countUnknown(t, o)
			})
			want := counters.TransferRejected
			var filed []string
			if junk {
				want, filed = counters.TransferJunked, []string{"junk"}
			}
			s.send("alt.a,alt.b", "<1@x.example>", "", want, filed...)
			s.send("alt.a", "<2@x.example>", "", want, filed...)
			s.send("alt.a,"+transferGroup, "<3@x.example>", "", counters.TransferAccepted, transferGroup)
			s.send("alt.a", "<4@x.example>", "Control: cancel <none@x.example>\r\n", want, filed...)
			s.send("alt.a", "<5@x.example>", "Control: newgroup alt.a\r\n", want, filed...)
			s.send("alt.a", "<6@x.example>", "Supersedes: <none@x.example>\r\n", want, filed...)
			if got, _ := s.fileIn("alt.a", "<old@x.example>", s.date("Date", -91*24*time.Hour)); got != counters.TransferRejected {
				t.Errorf("an old article: %v", got)
			}
			if got, _, _ := s.service.OfferTransfer(t.Context(), "<1@x.example>", false); got != counters.TransferRefused {
				t.Errorf("a second offer: %v", got)
			}
			if got := counted(); got != "alt.a:2 alt.b:1" {
				t.Errorf("counted %q", got)
			}
		})
	}
}

// An article that is deferred comes again, and counts then.
func TestADeferredArticleDoesNotCount(t *testing.T) {
	var counted func() string
	full := false
	s := newJunkSite(t, junkRules, func(o *admission.Options) {
		counted = countUnknown(t, o)
		o.History = failingFiling{o.History, &full}
	})
	full = true
	s.send("alt.a", "<1@x.example>", "", counters.TransferDeferred)
	if got := counted(); got != "" {
		t.Errorf("counted %q while the store fails", got)
	}
	full = false
	s.send("alt.a", "<1@x.example>", "", counters.TransferJunked, "junk")
	if got := counted(); got != "alt.a:1" {
		t.Errorf("counted %q", got)
	}
}

// failingFiling is an article store that files nothing while broken is set.
type failingFiling struct {
	admission.ArticleStore
	broken *bool
}

func (f failingFiling) Record(ctx context.Context, article articles.Article, apply func(articles.Filing) error) error {
	if *f.broken {
		return errors.New("the store takes nothing")
	}
	return f.ArticleStore.Record(ctx, article, apply)
}

// junkListOf gives a site a junk list.
func (s *transferSite) junkListOf(patterns ...string) int {
	s.t.Helper()
	list, err := junklist.Parse([]byte(strings.Join(patterns, "\n")))
	if err != nil {
		s.t.Fatal(err)
	}
	return s.service.PublishJunkList(list)
}

// What names only groups on the junk list is rejected and not counted. If it
// names others too, it is kept and counts for those. A pattern that is taken off
// lets its groups come back.
func TestTheJunkList(t *testing.T) {
	var counted func() string
	s := newJunkSite(t, junkRules, func(o *admission.Options) { counted = countUnknown(t, o) })
	const junked, rejected = counters.TransferJunked, counters.TransferRejected
	s.send("alt.spam.a,alt.other", "<0@x.example>", "", junked, "junk")
	if got := s.junkListOf("alt.spam.*", "sci.odd", "local.*"); got != 1 || counted() != "alt.other:1" {
		t.Errorf("the list took %d groups out, left are %q", got, counted())
	}
	s.send("alt.spam.a", "<1@x.example>", "", rejected)
	if known, _ := articlestest.Lookup(t, s.history, "<1@x.example>"); !known {
		t.Error("a rejected article is not in history")
	}
	s.send("alt.spam.a,sci.odd,alt.spam.b.c", "<2@x.example>", "", rejected)
	s.send("alt.spam.a,alt.other,sci.odd", "<3@x.example>", "", junked, "junk")
	s.send("alt.spam", "<4@x.example>", "", junked, "junk")
	if got := counted(); got != "alt.other:2 alt.spam:1" {
		t.Errorf("counted %q", got)
	}
	// The list has the carried group too, and does not affect it.
	s.send(transferGroup, "<5@x.example>", "", counters.TransferAccepted, transferGroup)
	s.send(transferGroup+",alt.spam.a", "<6@x.example>", "", counters.TransferAccepted, transferGroup)

	if got := s.junkListOf("sci.odd"); got != 0 {
		t.Errorf("a shorter list took %d groups out", got)
	}
	s.send("alt.spam.a", "<7@x.example>", "", junked, "junk")
	if got := counted(); got != "alt.other:2 alt.spam:1 alt.spam.a:1" {
		t.Errorf("counted %q after the release", got)
	}

	// The operator can create a group on the list.
	if _, err := s.service.SetGroup([]string{"sci.odd", "false"}, true); err != nil {
		t.Fatal(err)
	}
	s.send("sci.odd", "<8@x.example>", "", counters.TransferAccepted, "sci.odd")
}

// Without junk, the list keeps groups out of the counts.
func TestTheJunkListWithoutJunk(t *testing.T) {
	var counted func() string
	s := newJunkSite(t, junkRules, func(o *admission.Options) {
		o.Articles.Junk = false
		counted = countUnknown(t, o)
	})
	s.junkListOf("alt.*", "!alt.good.*")
	s.send("alt.a", "<1@x.example>", "", counters.TransferRejected)
	s.send("alt.a,alt.good.b", "<2@x.example>", "", counters.TransferRejected)
	if got := counted(); got != "alt.good.b:1" {
		t.Errorf("counted %q", got)
	}
}

// A newgroup for a group on the list is rejected, whatever unknown groups its
// article names. If it names a carried one, it is filed there and not listed for
// review. A genuine one creates the group.
func TestNewgroupsAndTheJunkList(t *testing.T) {
	s := newJunkSite(t, junkRules)
	s.junkListOf("comp.*")
	newgroup := func(id, newsgroups, group string, want counters.TransferDisposition, filed ...string) {
		t.Helper()
		s.send(newsgroups, id, "Control: newgroup "+group+"\r\n"+signatureHeader, want, filed...)
	}
	listed := func(want int) {
		t.Helper()
		if list, err := s.service.ListControls(t.Context(), nil); err != nil || list.Count != want {
			t.Errorf("%d messages wait for review, %v; want %d", list.Count, err, want)
		}
	}
	const rejected, accepted = counters.TransferRejected, counters.TransferAccepted
	s.send("comp.new", "<1@x.example>", "Control: newgroup comp.new\r\n", rejected)
	s.send("alt.other", "<2@x.example>", "Control: newgroup comp.new\r\n", rejected)
	s.send(transferGroup, "<3@x.example>", "Control: newgroup comp.new\r\n", accepted, "control.newgroup")
	checker := &gateChecker{}
	s.checkedBy(checker)
	for i, verdict := range []controlkeys.Verdict{forged, unknown, keyOff, otherKey, unchecked} {
		checker.verdict = verdict
		newgroup(fmt.Sprintf("<bad%d@x.example>", i), "comp.new", "comp.new", rejected)
		newgroup(fmt.Sprintf("<carried%d@x.example>", i), transferGroup, "comp.new", accepted, "control.newgroup")
	}
	listed(0)
	s.send(transferGroup, "<4@x.example>", "Control: newgroup alt.new\r\n", accepted, "control.newgroup")
	listed(1)

	checker.verdict = s.signedNow()
	newgroup("<good@x.example>", "comp.new", "comp.new", accepted, "control.newgroup")
	s.send("comp.new", "<5@x.example>", "", accepted, "comp.new")
	// The group is carried now, so a message about it is listed as any other.
	s.send("comp.new", "<6@x.example>", "Control: newgroup comp.new moderated\r\n", accepted, "control.newgroup")
	listed(2)
}
