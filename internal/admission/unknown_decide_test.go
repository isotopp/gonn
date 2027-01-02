package admission_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/groups"
)

// create sends the groups without a question, and returns the output.
func (s *proposalSite) create(args ...string) (string, error) {
	return s.service.CreateUnknownGroups(s.t.Context(), append([]string{""}, args...))
}

func (s *proposalSite) wantGroup(want groups.Group) {
	s.t.Helper()
	got, carried := s.service.Groups().Lookup(want.Name)
	if !carried || got.Moderated != want.Moderated || got.Description != want.Description {
		s.t.Errorf("%s is %+v, %v; want %+v", want.Name, got, carried, want)
	}
}

func (s *proposalSite) groupFile() string {
	s.t.Helper()
	data, err := os.ReadFile(filepath.Join(s.dir, "groups.yaml"))
	if err != nil && !os.IsNotExist(err) {
		s.t.Fatal(err)
	}
	return string(data)
}

// wantNothingChanged compares with the group file and the proposals before.
func (s *proposalSite) wantNothingChanged(file, proposed string) {
	s.t.Helper()
	if got := s.groupFile(); got != file {
		s.t.Errorf("groups.yaml changed to\n%s", got)
	}
	if got := s.proposed(); got != proposed {
		s.t.Errorf("proposed are %q; want %q", got, proposed)
	}
}

func TestCreateUnknownGroups(t *testing.T) {
	s := newProposalSite(t)
	s.articles("local.plain", "")
	s.offer("local.once", "")
	s.articles("local.told", "")
	s.told()
	s.newgroup("local.open")
	s.newgroup("local.waits")
	s.checker.verdict = keyOff
	s.offer("local.signed", "Control: newgroup local.signed\r\n"+signatureHeader)

	// A group that is no proposal yet can be created by name.
	got, err := s.create("local.plain", "local.once", "local.told", "local.open moderated", "local.signed", "local.plain", transferGroup)
	const want = "local.test: the site carries the group already\n" +
		"created local.plain\ncreated local.once\ncreated local.told, moderated\ncreated local.open, moderated\ncreated local.signed\n"
	if err != nil || got != want {
		t.Errorf("printed %q, %v; want %q", got, err, want)
	}
	s.wantGroup(groups.Group{Name: "local.plain"})
	s.wantGroup(groups.Group{Name: "local.once"})
	s.wantGroup(groups.Group{Name: "local.told", Moderated: true, Description: "Told 2J"})
	s.wantGroup(groups.Group{Name: "local.open", Moderated: true})
	s.wantGroup(groups.Group{Name: "local.signed"})
	if got := s.pending(); got != "local.waits" {
		t.Errorf("on the review list are %q", got)
	}
	if got := s.proposed(); got != "local.waits" {
		t.Errorf("proposed are %q", got)
	}
	s.send("local.plain", "<arrives@y.example>", "", counters.TransferAccepted, "local.plain")
}

// Each of these changes nothing, also for the good group before it.
func TestCreateUnknownGroupsRefuses(t *testing.T) {
	s := newProposalSite(t)
	s.articles("local.good", "")
	s.articles("local.approved", "Approved: x@example.net\r\n")
	s.articles("local.bad", "")
	s.junkListOf("local.bad")
	file, proposed := s.groupFile(), s.proposed()
	for arg, want := range map[string]string{
		"local.never":      "create it with gonn group add",
		"local.bad":        "junk list",
		"local.approved":   "say --moderated or --moderated=false",
		"local.good maybe": "want moderated or unmoderated",
		"local..x":         "invalid newsgroup name",
		"junk":             "junk is the group for articles that name no carried group; it cannot be added",
	} {
		got, err := s.create("local.good unmoderated", arg)
		if arg == "local.good maybe" {
			got, err = s.create(arg)
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: printed %q, %v; want %q", arg, got, err, want)
		}
		s.wantNothingChanged(file, proposed)
	}
	if got, err := s.create("local.approved unmoderated"); err != nil || got != "created local.approved\n" {
		t.Errorf("printed %q, %v", got, err)
	}
}

// What was shown must still be so. More articles are no change.
func TestCreateUnknownGroupAsShown(t *testing.T) {
	s := newProposalSite(t)
	s.articles("local.new", "")
	shown := func() string {
		answer, err := s.service.LookUpUnknownGroup(t.Context(), "local.new")
		if err != nil || answer.Group == nil {
			t.Fatalf("%+v, %v", answer, err)
		}
		return admission.ChoiceOf([]admission.UnknownGroup{*answer.Group})
	}
	before := shown()
	s.articles("local.new", "")
	if shown() != before {
		t.Error("more articles are a change")
	}
	s.newgroup("local.new")
	file := s.groupFile()
	if got, err := s.service.CreateUnknownGroups(t.Context(), []string{before, "local.new"}); !errors.Is(err, admission.ErrChoiceChanged) {
		t.Errorf("printed %q, %v", got, err)
	}
	s.wantNothingChanged(file, "local.new")
	if _, err := s.service.CreateUnknownGroups(t.Context(), []string{shown(), "local.new"}); err != nil {
		t.Error(err)
	}
	if answer, err := s.service.LookUpUnknownGroup(t.Context(), "local.new"); err != nil || answer.Group != nil || !strings.Contains(answer.Settled, "carries") {
		t.Errorf("%+v, %v", answer, err)
	}
	if got, err := s.service.CreateUnknownGroups(t.Context(), []string{before, "local.new"}); err != nil || !strings.Contains(got, "already") {
		t.Errorf("a group that is carried meanwhile: %q, %v", got, err)
	}
}

func TestCreateGroupsLike(t *testing.T) {
	s := newProposalSite(t)
	s.withDefaultKeys()
	s.articles("odd.a", "")
	s.articles("odd.b", "Approved: x@example.net\r\n")
	s.newgroup("odd")
	s.offer("odd.once", "")
	s.offer("odd.twice", "")
	s.articles("odder.a", "")
	s.articles("rec.new", "")
	names := func(name string) (string, string) {
		list, err := s.service.GroupsLike(t.Context(), name)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, group := range list.Groups {
			names = append(names, group.Name)
		}
		return strings.Join(names, " "), admission.ChoiceOf(list.Groups)
	}
	// A group that is named is one of them, proposal or not.
	if got, _ := names("odd.once"); got != "odd odd.a odd.b odd.once" {
		t.Errorf("like odd.once are %q", got)
	}
	got, shown := names("odd.a")
	if got != "odd odd.a odd.b" {
		t.Errorf("like odd.a are %q", got)
	}
	ctx, named := control.CollectThings(t.Context())
	like := func(shown, name string) (string, error) {
		return s.service.CreateGroupsLike(ctx, []string{shown, name})
	}
	file := s.groupFile()
	s.newgroup("odd.late")
	if got, err := like(shown, "odd.a"); !errors.Is(err, admission.ErrChoiceChanged) {
		t.Errorf("with a new proposal: %q, %v", got, err)
	}
	if got, err := like("", "rec.new"); err == nil || !strings.Contains(err.Error(), "rec.*") {
		t.Errorf("with a key: %q, %v", got, err)
	}
	if got, err := like("", "odd.never"); err == nil {
		t.Errorf("a group never seen: %q", got)
	}
	s.wantNothingChanged(file, "odd odd.a odd.b odd.late odder.a rec.new")

	_, shown = names("odd.a")
	if got, err := like(shown, "odd.a"); err != nil || got != "created odd\ncreated odd.a\ncreated odd.b, moderated\ncreated odd.late\n" {
		t.Errorf("printed %q, %v", got, err)
	}
	// The journal has the group of the argument already.
	if got := strings.Join(*named, " "); got != "odd odd.b odd.late" {
		t.Errorf("the journal gets the groups %q", got)
	}
	if got := s.proposed(); got != "odder.a rec.new" {
		t.Errorf("proposed are %q", got)
	}
	if got := s.pending(); got != "" {
		t.Errorf("on the review list are %q", got)
	}
}

// The groups are chosen without the lock that every article takes. What changes
// between that and the creation is a change since the question all the same.
func TestCreateSeesWhatChangesMeanwhile(t *testing.T) {
	carry := func(s *proposalSite) {
		if _, err := s.service.SetGroup([]string{"odd.a", "false"}, true); err != nil {
			s.t.Fatal(err)
		}
	}
	for name, tc := range map[string]struct {
		change func(s *proposalSite)
		// like and named say whether --like and create refuse, if they had a question.
		like, named bool
		// without is what CreateGroupsLike prints if it had none.
		without string
	}{
		"nothing":           {func(*proposalSite) {}, false, false, "created odd.a\ncreated odd.b, moderated\n"},
		"more articles":     {func(s *proposalSite) { s.articles("odd.a", "") }, false, false, "created odd.a\ncreated odd.b, moderated\n"},
		"carried":           {carry, true, true, ""},
		"on the junk list":  {func(s *proposalSite) { s.junkListOf("odd.b") }, true, true, "created odd.a\n"},
		"a newgroup":        {func(s *proposalSite) { s.newgroup("odd.b") }, true, true, "created odd.a\ncreated odd.b\n"},
		"a new proposal":    {func(s *proposalSite) { s.newgroup("odd.c") }, true, false, "created odd.a\ncreated odd.b, moderated\ncreated odd.c\n"},
		"an open article":   {func(s *proposalSite) { s.offer("odd.b", "") }, true, true, "created odd.a\ncreated odd.b\n"},
		"another hierarchy": {func(s *proposalSite) { s.newgroup("odder.c") }, false, false, "created odd.a\ncreated odd.b, moderated\n"},
	} {
		t.Run(name, func(t *testing.T) {
			site := func() (*proposalSite, string, func()) {
				s := newProposalSite(t)
				s.articles("odd.a", "")
				s.articles("odd.b", "Approved: x@example.net\r\n")
				list, err := s.service.GroupsLike(t.Context(), "odd.a")
				if err != nil {
					t.Fatal(err)
				}
				return s, admission.ChoiceOf(list.Groups), sync.OnceFunc(func() { tc.change(s) })
			}
			check := func(command string, s *proposalSite, refuses bool, out string, err error) {
				t.Helper()
				if (err != nil) != refuses {
					t.Errorf("%s printed %q, %v; want a refusal: %v", command, out, err, refuses)
				}
				if _, carried := s.service.Groups().Lookup("odd.b"); carried == refuses {
					t.Errorf("%s: odd.b is carried: %v", command, carried)
				}
			}
			s, shown, change := site()
			out, err := s.service.CreateGroupsLikeWhile(t.Context(), []string{shown, "odd.a"}, change)
			check("--like", s, tc.like, out, err)
			s, shown, change = site()
			out, err = s.service.CreateUnknownGroupsWhile(t.Context(), []string{shown, "odd.a", "odd.b moderated"}, change)
			check("create", s, tc.named, out, err)
			s, _, change = site()
			if out, err := s.service.CreateGroupsLikeWhile(t.Context(), []string{"", "odd.a"}, change); out != tc.without || (err != nil) != (tc.without == "") {
				t.Errorf("without a question: %q, %v; want %q", out, err, tc.without)
			}
		})
	}
	s := newProposalSite(t)
	s.articles("odd.a", "")
	next := 0
	out, err := s.service.CreateGroupsLikeWhile(t.Context(), []string{"", "odd.a"}, func() { next++; s.newgroup(fmt.Sprintf("odd.n%d", next)) })
	if !errors.Is(err, admission.ErrChoiceChanged) || next > 10 {
		t.Errorf("with a change each time: %q, %v after %d", out, err, next)
	}
}

// All or none: a failed write leaves every group, proposal and newgroup.
func TestCreateGroupsFailsWhole(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write in every directory")
	}
	s := newProposalSite(t)
	s.articles("odd.a", "")
	s.newgroup("odd.b")
	file, carried := s.groupFile(), len(s.service.Groups().Entries())
	if err := os.Chmod(s.dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(s.dir, 0o700) })
	if got, err := s.service.CreateGroupsLike(t.Context(), []string{"", "odd.a"}); err == nil {
		t.Errorf("--like printed %q", got)
	}
	if got, err := s.create("odd.a", "odd.b"); err == nil {
		t.Errorf("create printed %q", got)
	}
	s.wantNothingChanged(file, "odd.a odd.b")
	if got := len(s.service.Groups().Entries()); got != carried {
		t.Errorf("%d groups are carried; want %d", got, carried)
	}
	if got := s.pending(); got != "odd.b" {
		t.Errorf("on the review list are %q", got)
	}
	if err := os.Chmod(s.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if got, err := s.service.CreateGroupsLike(t.Context(), []string{"", "odd.a"}); err != nil || got != "created odd.a\ncreated odd.b\n" {
		t.Errorf("printed %q, %v", got, err)
	}
}

// The junk list takes newgroups with any signature off the review list, but no
// other message, and none for a carried group.
func TestDismissJunked(t *testing.T) {
	s := newProposalSite(t)
	s.newgroup("odd.a")
	s.newgroup("odd")
	s.newgroup("misc.b")
	s.offer("odd.gone", "Control: rmgroup odd.gone\r\n")
	s.offer(transferGroup, "Control: newgroup "+transferGroup+" moderated\r\n")
	s.checker.verdict = keyOff
	s.offer("odd.signed", "Control: newgroup odd.signed\r\n"+signatureHeader)
	before := strings.Fields(s.pending())
	s.junkListOf("odd.*", "odd", "local.*")
	if n, err := s.service.DismissJunked(t.Context()); err != nil || n != 3 {
		t.Errorf("dismissed %d, %v; want 3 of %q", n, err, before)
	}
	left := " " + s.pending() + " "
	for name, want := range map[string]bool{"odd": false, "odd.a": false, "odd.signed": false, "misc.b": true, transferGroup: true} {
		if got := strings.Contains(left, " "+name+" "); got != want {
			t.Errorf("%s waits: %v; want %v, of %q", name, got, want, left)
		}
	}
	if n, err := s.service.DismissJunked(t.Context()); err != nil || n != 0 {
		t.Errorf("a second time %d, %v", n, err)
	}
}
