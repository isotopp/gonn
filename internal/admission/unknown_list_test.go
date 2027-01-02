package admission_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/controlkeys"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/proposals"
	"github.com/isotopp/gonn/internal/unknowngroups"
)

// proposalSite is a junkSite that counts unknown groups.
type proposalSite struct {
	*junkSite
	table    *unknowngroups.Table
	controls *metadata.Store
	checker  *gateChecker
	sent     int
}

func newProposalSite(t *testing.T, change ...func(*admission.Options)) *proposalSite {
	t.Helper()
	s := &proposalSite{checker: &gateChecker{}}
	s.junkSite = newJunkSite(t, junkRules, append([]func(*admission.Options){func(o *admission.Options) {
		table, err := unknowngroups.Open(t.Context(), o.Controls, o.Now)
		if err != nil {
			t.Fatal(err)
		}
		o.Unknown, s.table, s.controls = table, table, o.Controls
	}}, change...)...)
	s.checkedBy(s.checker)
	return s
}

// newgroup sends an unsigned newgroup, and returns its Message-ID.
func (s *proposalSite) newgroup(group string) string {
	s.t.Helper()
	return s.offer(group, "Control: newgroup "+group+"\r\n")
}

func (s *proposalSite) offer(newsgroups, headers string) string {
	s.t.Helper()
	s.sent++
	s.now = s.now.Add(time.Second)
	id := fmt.Sprintf("<%d@y.example>", s.sent)
	if got, err := s.fileIn(newsgroups, id, s.date("Date", 0)+headers); got != counters.TransferJunked && got != counters.TransferAccepted {
		s.t.Fatalf("%s %q: %v, %v", newsgroups, headers, got, err)
	}
	return id
}

// told sends a newgroup for local.told with a description that is not safe to
// show.
func (s *proposalSite) told() {
	s.t.Helper()
	body := strings.Replace(transferArticle("local.told", "<told@y.example>", s.date("Date", 0)+"Control: newgroup local.told moderated\r\n"),
		"body\r\n", "For your newsgroups file:\r\nlocal.told\tTold \u202e\u009b2J (Moderated)\r\n", 1)
	if got, err := s.fileRaw("<told@y.example>", body); got != counters.TransferJunked {
		s.t.Fatalf("%v, %v", got, err)
	}
}

func (s *proposalSite) withDefaultKeys() {
	s.t.Helper()
	dir := s.t.TempDir()
	keys, err := controlkeys.Load(dir)
	if err != nil {
		s.t.Fatal(err)
	}
	if keys, _, err = keys.InstallDefaults(dir); err != nil {
		s.t.Fatal(err)
	}
	s.service.PublishControlChecks(admission.ControlChecks{Checker: s.checker, Keys: keys})
}

// articles sends three articles of two authors.
func (s *proposalSite) articles(group, headers string) {
	s.t.Helper()
	for _, author := range []string{"a", "a", "b"} {
		s.sent++
		id := fmt.Sprintf("<%d@y.example>", s.sent)
		raw := strings.Replace(transferArticle(group, id, s.date("Date", 0)+headers), "poster@", author+"@", 1)
		if got, err := s.fileRaw(id, raw); got != counters.TransferJunked {
			s.t.Fatalf("%s: %v, %v", group, got, err)
		}
	}
}

func (s *proposalSite) list(all bool) admission.UnknownGroups {
	s.t.Helper()
	list, err := s.service.ListUnknownGroups(s.t.Context(), all)
	if err != nil {
		s.t.Fatal(err)
	}
	if count, err := s.service.CountProposals(s.t.Context()); err != nil || count != list.Proposals {
		s.t.Errorf("%d proposals are counted, %v; the list has %d", count, err, list.Proposals)
	}
	return list
}

// proposed gives the names of the proposals.
func (s *proposalSite) proposed() string {
	s.t.Helper()
	var names []string
	for _, group := range s.list(false).Groups {
		names = append(names, group.Name)
	}
	return strings.Join(names, " ")
}

// pending gives the groups on the review list, in its order.
func (s *proposalSite) pending() string {
	s.t.Helper()
	list, err := s.service.ListControls(s.t.Context(), nil)
	if err != nil {
		s.t.Fatal(err)
	}
	var names []string
	for _, control := range list.Pending {
		names = append(names, control.Scope)
	}
	return strings.Join(names, " ")
}

func TestListUnknownGroups(t *testing.T) {
	s := newProposalSite(t)
	s.withDefaultKeys()
	s.articles("local.new", "Approved: x@example.net\r\n")
	s.articles("rec.new", "")
	s.offer("local.once", "")
	s.told()

	list := s.list(true)
	if list.Proposals != 3 || len(list.Groups) != 4 {
		t.Fatalf("%d proposals of %d groups: %+v", list.Proposals, len(list.Groups), list)
	}
	const want = `proposals: 3
local.new
  default: create, since the site carries groups in local
  articles: 3, approved: 3, authors: 2
  moderation: the group may be moderated, since all articles are approved
  first: 2026-12-15T12:00:00Z, last: 2026-12-15T12:00:00Z
  peers: upstream
  last article: <3@y.example> Transfer test
local.once (no proposal yet)
  default: create, since the site carries groups in local
  articles: 1, approved: 0, authors: 1
  first: 2026-12-15T12:00:01Z, last: 2026-12-15T12:00:01Z
  peers: upstream
  last article: <7@y.example> Transfer test
local.told
  default: create, since a newgroup waits for review
  newgroup: <told@y.example> moderated, unsigned
  description: Told 2J
rec.new
`
	if got := list.Text(); !strings.HasPrefix(got, want) || !strings.Contains(got[len(want):], "rec.*") {
		t.Errorf("listed\n%s\nwant\n%s and the key for rec.*", got, want)
	}
	if rec := list.Groups[3]; !rec.Key || rec.Default != proposals.Junk {
		t.Errorf("rec.new: %+v; want junk because of its key", rec)
	}
	if got := s.proposed(); got != "local.new local.told rec.new" {
		t.Errorf("proposed are %q", got)
	}

	s.junkListOf("rec.new", "local.told")
	if got := s.proposed(); got != "local.new" {
		t.Errorf("with a junk list, proposed are %q", got)
	}
}

// A group leaves the counts, the proposals and the review list in whatever way it
// comes to be carried.
func TestACarriedGroupIsNoProposal(t *testing.T) {
	for name, carry := range map[string]func(s *proposalSite, waits string) error{
		"add": func(s *proposalSite, _ string) error {
			_, err := s.service.SetGroup([]string{"comp.new", "true"}, true)
			return err
		},
		"apply": func(s *proposalSite, _ string) error {
			_, err := s.service.ApplyGroups([]string{"add comp.new moderated\n"})
			return err
		},
		"approve": func(s *proposalSite, waits string) error {
			_, err := s.service.ReviewControl(s.t.Context(), []string{waits}, true)
			return err
		},
		"reload": func(s *proposalSite, _ string) error {
			path := filepath.Join(s.dir, "groups.yaml")
			file, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if err := os.WriteFile(path, []byte(strings.Replace(string(file), "groups:\n", "groups:\n  - {name: comp.new, moderated: true}\n", 1)), 0o600); err != nil {
				return err
			}
			reload, err := s.service.PrepareGroupsReload()
			if err == nil {
				reload.Commit()
			}
			return err
		},
		"newgroup": func(s *proposalSite, _ string) error {
			s.checker.verdict = s.signedNow()
			s.offer("comp.new", "Control: newgroup comp.new moderated\r\n"+signatureHeader)
			return nil
		},
		"checkgroups": func(s *proposalSite, _ string) error {
			s.checker.verdict = s.signedNow()
			id := "<list@y.example>"
			_, err := s.fileRaw(id, strings.Replace(transferArticle("comp.new", id, s.control("checkgroups comp #1")), "body\r\n", "comp.new\tNew (Moderated)\r\n", 1))
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newProposalSite(t)
			s.articles("comp.new", "")
			waits := s.newgroup("comp.new")
			s.newgroup("comp.other")
			if got := s.proposed(); got != "comp.new comp.other" {
				t.Fatalf("proposed are %q", got)
			}
			if err := carry(s, waits); err != nil {
				t.Fatal(err)
			}
			if _, carried := s.service.Groups().Lookup("comp.new"); !carried {
				t.Fatal("the group is not carried")
			}
			if got := s.proposed(); got != "comp.other" {
				t.Errorf("proposed are %q", got)
			}
			if got := s.pending(); got != "comp.other" {
				t.Errorf("on the review list are %q", got)
			}
			if rows := s.table.Groups(); len(rows) != 0 {
				t.Errorf("still counted: %+v", rows)
			}
		})
	}
}

// The statistics must not wait for a reload or a write, which hold the groups lock.
func TestProposalsAreCountedDuringAReload(t *testing.T) {
	s := newProposalSite(t)
	s.articles("local.new", "")
	s.newgroup("local.other")
	reload, err := s.service.PrepareGroupsReload()
	if err != nil {
		t.Fatal(err)
	}
	defer reload.Discard()
	counted := make(chan int, 1)
	go func() {
		count, err := s.service.CountProposals(t.Context())
		if err != nil {
			count = -1
		}
		counted <- count
	}()
	select {
	case count := <-counted:
		if count != 2 {
			t.Errorf("%d proposals are counted; want 2", count)
		}
	case <-time.After(5 * time.Second):
		t.Error("the count waits for the reload")
	}
}

// The group file can change while the daemon is stopped, and an article that is
// being decided on can bring a group back into the counts.
func TestCarriedGroupsAreFiltered(t *testing.T) {
	s := newProposalSite(t)
	s.articles("comp.new", "")
	s.newgroup("comp.new")
	var restarted *proposalSite
	carried, err := groups.NewCatalogue([]groups.Group{{Name: "comp.new"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := admission.TimeCarriedGroups(t.Context(), s.controls, carried, s.now); err != nil {
		t.Fatal(err)
	}
	if got := s.pending(); got != "" {
		t.Errorf("after a start, on the review list are %q", got)
	}
	restarted = newProposalSite(t, func(o *admission.Options) { o.Groups, o.Unknown = carried, s.table })
	if rows := s.table.Groups(); len(rows) != 0 {
		t.Errorf("after a start, counted are %+v", rows)
	}
	s.articles("comp.new", "") // The table is that of both.
	if got := restarted.list(true); len(got.Groups) != 0 {
		t.Errorf("listed are %+v", got)
	}
}

// Newgroups for groups that are not carried go first when the review list is
// full, and those in hierarchies that are not carried before others. Of the
// rest, a flood cannot push out what was there before.
func TestAFullReviewListKeepsTheBetterMessages(t *testing.T) {
	logged := captureLog(t)
	s := newProposalSite(t, func(o *admission.Options) { o.MaxPendingControls = 4 })
	wants := func(want string) {
		t.Helper()
		if got := s.pending(); got != want {
			t.Fatalf("on the review list are %q; want %q", got, want)
		}
	}
	s.newgroup("rec.first")
	s.newgroup("local.first")
	// It does not help to name a carried group too.
	s.offer("rec.second,"+transferGroup, "Control: newgroup rec.second\r\n")
	s.newgroup("rec.third")
	wants("local.first rec.first rec.second rec.third")
	for i := range 20 {
		s.newgroup(fmt.Sprintf("flood%d.group", i))
	}
	wants("local.first rec.first rec.second rec.third")
	s.newgroup("local.second")
	wants("local.first local.second rec.first rec.second")
	s.offer(transferGroup, "Control: rmgroup "+transferGroup+"\r\n")
	wants("local.test local.first local.second rec.first")
	s.checker.verdict = keyOff
	s.offer("comp.signed", "Control: newgroup comp.signed\r\n"+signatureHeader)
	wants("local.test comp.signed local.first local.second")
	for i := range 20 {
		s.newgroup(fmt.Sprintf("local.flood%d", i))
	}
	wants("local.test comp.signed local.first local.second")
	s.offer(transferModeratedGroup, "Approved: x@example.net\r\nControl: rmgroup "+transferModeratedGroup+"\r\n")
	s.offer("local.saved", "Control: rmgroup local.saved\r\n")
	want := "local.test comp.signed " + transferModeratedGroup + " local.saved"
	wants(want)
	s.offer("local.saved", "Control: newgroup local.saved moderated\r\n")
	wants(want)
	if n := logged.count("pending control list full"); n != 1 {
		t.Errorf("%d warnings of a full list in less than a minute; want one\n%s", n, logged.data.String())
	}
	if got := s.proposed(); !slices.Contains(strings.Fields(got), "comp.signed") {
		t.Errorf("proposed are %q", got)
	}
}

// A second message for the same group takes the place of the first, unless that
// has a better signature. That is not logged, as anybody can send them.
func TestOneNewgroupWaitsForEachUncarriedGroup(t *testing.T) {
	logged := captureLog(t)
	s := newProposalSite(t)
	s.newgroup("comp.new")
	second := s.offer("comp.new", "Control: newgroup comp.new moderated\r\n")
	if list := s.list(false); len(list.Groups) != 1 || list.Groups[0].Newgroup.MessageID != second || !list.Groups[0].Moderated {
		t.Errorf("listed are %+v; want %s", list, second)
	}
	s.checker.verdict = keyOff
	signed := s.offer("comp.new", "Control: newgroup comp.new\r\n"+signatureHeader)
	s.newgroup("comp.new")
	if list := s.list(false); len(list.Groups) != 1 || list.Groups[0].Newgroup.MessageID != signed {
		t.Errorf("listed are %+v; want %s", list, signed)
	}
	if text := logged.data.String(); text != "" {
		t.Errorf("logged %s", text)
	}
}

// Anybody can send a newgroup, and what the review list keeps of it is short.
func TestTheReviewListKeepsLittleOfAStranger(t *testing.T) {
	s := newProposalSite(t)
	send := func(id, group, from string) {
		t.Helper()
		raw := transferArticle("odd.group", id, s.date("Date", 0)+"Control: newgroup "+group+"\r\n")
		raw = strings.Replace(raw, "Poster <poster@example.net>", from, 1)
		if got, err := s.fileRaw(id, raw); got != counters.TransferJunked {
			t.Fatalf("%v, %v", got, err)
		}
	}
	longest := "odd." + strings.Repeat("x", groups.MaxNameBytes-4)
	send("<long@y.example>", longest+"x", "a@example.net")
	if got := s.pending(); got != "" {
		t.Errorf("a name of %d bytes is on the review list", len(got))
	}
	send("<fits@y.example>", longest, `"`+strings.Repeat("ü", 20_000)+`" <a@example.net>`)
	control, found, err := s.controls.PendingControl(t.Context(), "<fits@y.example>")
	if err != nil || !found || control.Scope != longest {
		t.Fatalf("the longest name is not on the review list: %v, %v", found, err)
	}
	if got := control.Sender; len(got) != 511 || !utf8.ValidString(got) {
		t.Errorf("the sender has %d bytes: %q", len(got), got)
	}
}
