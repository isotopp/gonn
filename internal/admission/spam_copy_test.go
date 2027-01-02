package admission_test

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/articles/articlestest"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/spamfilter"
)

// newCopySite is a site that drops crossposts, with buffers for junk and spam.
func newCopySite(t *testing.T, change ...func(*admission.Options)) *junkSite {
	t.Helper()
	return newOwnSite(t, []string{groups.Junk, groups.Spam}, junkRules,
		append(change, func(o *admission.Options) { o.Spam = spamfilter.New(dropAll()) })...)
}

// logged runs a test function and returns the log lines of it.
func logged(run func()) string {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(before)
	run()
	return log.String()
}

const spamGroups = transferGroup + ",alt.other"

// A copy of a dropped article is in the group spam and nowhere else. It is not
// passed on, and nothing that it says is done, not even in spam.
func TestDroppedArticlesAreInSpam(t *testing.T) {
	s := newCopySite(t)
	const spam, accepted, junked = counters.TransferSpam, counters.TransferAccepted, counters.TransferJunked
	s.send(transferGroup, "<kept@x.example>", "", accepted, transferGroup)
	s.send("alt.unknown", "<junk@x.example>", "", junked, "junk")
	s.send(spamGroups, "<copy@x.example>", "", spam, "spam")
	for i, header := range []string{
		"Supersedes: <kept@x.example>", "Control: cancel <kept@x.example>", "Supersedes: <junk@x.example>",
		"Control: cancel <copy@x.example>", "Control: newgroup alt.new", "Control: rmgroup " + transferGroup,
	} {
		s.send(spamGroups, fmt.Sprintf("<%d@x.example>", i), header+"\r\n", spam, "spam")
	}
	s.send("alt.unknown,alt.other", "<unknown@x.example>", "", spam, "spam")
	for _, id := range []string{"<kept@x.example>", "<junk@x.example>", "<copy@x.example>"} {
		if s.filedIn(id) == nil {
			t.Errorf("a dropped article withdrew %s", id)
		}
	}
	if len(s.offered.newsgroups) != 1 {
		t.Errorf("peers were offered %q", s.offered.newsgroups)
	}
	if list, err := s.service.ListControls(t.Context(), nil); err != nil || list.Count != 0 {
		t.Errorf("messages wait for review: %+v, %v", list, err)
	}
	if got := s.service.Counters(); got.Spam != 8 || got.Accepted != 1 || got.Junked != 1 || got.Rejected != 0 {
		t.Errorf("counters %+v", got)
	}
	if got, _, _ := s.service.OfferTransfer(t.Context(), "<copy@x.example>", false); got != counters.TransferRefused {
		t.Errorf("a second offer: %v", got)
	}
	// An article in junk withdraws nothing in spam.
	s.send("alt.unknown", "<cancel@x.example>", "Control: cancel <copy@x.example>\r\n", junked, "junk")
	if s.filedIn("<copy@x.example>") == nil {
		t.Error("an article in junk withdrew a copy")
	}
}

// The buffer of spam overwrites its own oldest copies, and nothing else.
func TestSpamWrapsAlone(t *testing.T) {
	s := newCopySite(t)
	const carried, unknown = "<carried@x.example>", "<unknown@x.example>"
	s.send(transferGroup, carried, "", counters.TransferAccepted, transferGroup)
	s.send("alt.unknown", unknown, "", counters.TransferJunked, "junk")
	id := func(i int) string { return fmt.Sprintf("<wrap%d@x.example>", i) }
	body := strings.Repeat(strings.Repeat("x", 70)+"\r\n", 140)
	const count = 200 // About 2 MB.
	for i := range count {
		if got, err := s.fileRaw(id(i), transferArticle(spamGroups, id(i), s.date("Date", 0))+body); got != counters.TransferSpam {
			t.Fatalf("article %d: %v, %v", i, got, err)
		}
	}
	for id, want := range map[string]bool{carried: true, unknown: true, id(0): false, id(count - 1): true} {
		_, found := articlestest.Lookup(t, s.history, id)
		if found == nil {
			t.Fatalf("%s is not in the index", id)
		}
		if raw, err := s.storage.ReadArticle(found.Token); err != nil || (raw != nil) != want {
			t.Errorf("%s is there: %t, %v; want %t", id, raw != nil, err, want)
		}
	}
}

// Without a copy the peer gets the same answer, history has the Message-ID, and
// one line in a minute is logged.
func TestDroppedWithoutACopy(t *testing.T) {
	s := newCopySite(t, func(o *admission.Options) { o.Articles.MaxBytes = 1 << 20 })
	dropped := func(s *junkSite, id, body string) {
		t.Helper()
		if got, err := s.fileRaw(id, transferArticle(spamGroups, id, s.date("Date", 0))+body); got != counters.TransferSpam || err != nil {
			t.Errorf("%s: %v, %v", id, got, err)
		}
		if known, stored := articlestest.Lookup(t, s.history, id); !known || stored != nil {
			t.Errorf("%s: in history %t, stored %t", id, known, stored != nil)
		}
	}
	const warning = "no copy of a dropped article is kept"
	log := logged(func() {
		dropped(s, "<large@x.example>", strings.Repeat(strings.Repeat("x", 70)+"\r\n", 3000))
		s.send(spamGroups, "<small@x.example>", "", counters.TransferSpam, "spam")
		// A buffer that is closed fails as one on a broken disk does.
		if err := s.storage.Active().Buffers["spam"].Close(); err != nil {
			t.Fatal(err)
		}
		dropped(s, "<closed@x.example>", "")
		if _, err := s.storage.RetireBuffer(t.Context(), []string{"spam"}); err != nil {
			t.Fatal(err)
		}
		dropped(s, "<retired@x.example>", "")
	})
	if strings.Count(log, warning) != 1 || !strings.Contains(log, "<large@x.example>") {
		t.Errorf("logged:\n%s", log)
	}
	s.send(transferGroup, "<carried@x.example>", "", counters.TransferAccepted, transferGroup)

	rule := newOwnSite(t, []string{groups.Spam}, "  - {name: rest, groups: 'local.*', to: spam}\n"+junkRules,
		func(o *admission.Options) { o.Spam = spamfilter.New(dropAll()) })
	if log := logged(func() { dropped(rule, "<rule@x.example>", "") }); !strings.Contains(log, "uses the metabuf spam") {
		t.Errorf("a storage rule uses the metabuf: %s", log)
	}

	fail := true
	unfiled := newCopySite(t, func(o *admission.Options) { o.History = failingFiling{o.History, &fail} })
	if log := logged(func() { dropped(unfiled, "<unfiled@x.example>", "") }); strings.Count(log, warning) != 1 {
		t.Errorf("the article store does not file the copy: %s", log)
	}
}

// A site that carries a group called spam keeps it, has no copies, and is not
// told so again and again. No other site can add the group.
func TestTheNameSpamIsReserved(t *testing.T) {
	carry := func(o *admission.Options) {
		var err error
		if o.Groups, err = o.Groups.WithGroup(groups.Group{Name: groups.Spam}); err != nil {
			t.Fatal(err)
		}
	}
	old := newCopySite(t, carry)
	if log := logged(func() { old.send(spamGroups, "<1@x.example>", "", counters.TransferSpam) }); log != "" {
		t.Errorf("logged:\n%s", log)
	}
	old.send("spam", "<2@x.example>", "", counters.TransferAccepted, "spam")
	if _, err := old.service.RemoveGroup([]string{"spam"}); err != nil {
		t.Error(err)
	}

	s := newCopySite(t)
	const want = "spam is the group for articles that the spam filter dropped; it cannot be added"
	if _, err := s.service.SetGroup([]string{"spam", "false"}, true); err == nil || err.Error() != want {
		t.Errorf("group add spam: %v", err)
	}
	s.send(transferGroup, "<newgroup@x.example>", "Control: newgroup spam\r\n", counters.TransferAccepted, "control.newgroup")
	if list, err := s.service.ListControls(t.Context(), nil); err != nil || list.Count != 0 {
		t.Errorf("a newgroup for spam waits for review: %+v, %v", list, err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, "groups.yaml"), []byte("groups:\n  - {name: spam, moderated: false}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if reload, err := s.service.PrepareGroupsReload(); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("a reload adds spam: %v", err)
		reload.Discard()
	}
	// An article for a group spam that the site does not carry is like others.
	s.send("spam", "<3@x.example>", "", counters.TransferJunked, "junk")
}
