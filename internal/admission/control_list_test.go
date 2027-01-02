package admission_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/controlkeys"
)

// A stranger can name many hierarchies. The list has the first ones and says how many
// there are, and the message by itself has them all.
func TestTheListCutsALongScope(t *testing.T) {
	s := newReviewSite(t, 100)
	s.carry("comp.lang.go")
	var names []string
	for i := range 25 {
		names = append(names, fmt.Sprintf("h%02d", i))
	}
	first, all := strings.Join(names[:20], " "), strings.Join(names, " ")
	long := strings.Repeat("x", 3000)
	day := time.Unix(1740000000, 0)
	for i, test := range []struct {
		scope  string // as the message has it
		listed string
		count  int // 0 if the scope is not cut
		fresh  string
		freshs int
		whole  string // as the message by itself has it
	}{
		{first, first, 0, first, 0, first},
		{all, first, 25, first, 25, all},
		// What the message is for comes before what it leaves out.
		{all + " !h00.b", first, 26, first, 25, "!h00.b " + all},
		{"comp !comp.a !comp.b", "!comp.a !comp.b comp", 0, "", 0, "!comp.a !comp.b comp"},
		{"comp " + first, "comp " + strings.Join(names[:19], " "), 21, first, 0, "comp " + first},
		{long, long[:497] + "…", 1, long[:497] + "…", 1, long},
	} {
		id := fmt.Sprintf("<cut-%d@example.net>", i)
		s.acceptCheckgroups(id, "checkgroups "+test.scope+" #7", day, strings.Fields(test.scope)[0]+".b\tx\r\n")
		list, err := s.service.ListControls(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		at := slices.IndexFunc(list.Pending, func(c admission.ListedControl) bool { return c.MessageID == id })
		if at < 0 {
			t.Fatalf("%.80q is not listed", test.scope)
		}
		got := list.Pending[at]
		if got.Scope != test.listed || got.ScopeCount != test.count || strings.Join(got.NewHierarchies, " ") != test.fresh || got.NewCount != test.freshs {
			t.Errorf("%.80q is listed as %+v", test.scope, got)
		}
		// The admin interface compares the two.
		if found, err := s.service.FindControl(t.Context(), []string{id}); err != nil || asJSON(t, found.Message) != asJSON(t, got) {
			t.Errorf("%.80q is found as %+v, %v", test.scope, found.Message, err)
		}
		details, err := s.service.ShowControl(t.Context(), []string{id})
		if err != nil {
			t.Fatal(err)
		}
		if whole := details.Message; whole.Scope != test.whole || whole.ScopeCount != 0 || whole.NewCount != 0 || !strings.Contains(details.Text(), "command: checkgroups "+test.whole+" #7\n") {
			t.Errorf("%.80q by itself is %+v", test.scope, whole)
		}
		if comparison := s.compare(id); comparison.Message.Scope != test.whole {
			t.Errorf("%.80q is compared as %+v", test.scope, comparison.Message)
		}
	}
	for _, want := range []string{
		"<cut-0@example.net>\tcheckgroups " + first + " #7 (new to this site: " + first + ")\tnot checked\n",
		"<cut-2@example.net>\tcheckgroups " + first + " and 6 more #7 (new to this site: " + first + " and 5 more)\tnot checked\n",
	} {
		if got := s.list(); !strings.Contains(got, want) {
			t.Errorf("no line %q in\n%.3000s", want, got)
		}
	}
}

// Each entry of the list is short, whatever a stranger made long.
func TestTheListIsShort(t *testing.T) {
	s := newReviewSite(t, 1000)
	day := time.Unix(1740000000, 0)
	const entries = 20
	for i := range entries {
		pre := fmt.Sprintf(" h%d", i)
		s.acceptCheckgroups(fmt.Sprintf("<many-%d@example.net>", i), "checkgroups"+pre+different(999, pre, "")+" #"+strings.Repeat("1", 5000), day, "b.c\tx\r\n")
		s.acceptCheckgroups(fmt.Sprintf("<long-%d@example.net>", i), "checkgroups"+pre+different(100, pre+strings.Repeat("x", 400), ""), day, "b.c\tx\r\n")
	}
	list, err := s.service.ListControls(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Pending) != 2*entries || len(encoded) > 2*entries*4000 || len(list.Text()) > 2*entries*4000 {
		t.Errorf("%d entries have %d bytes of JSON and %d of text", len(list.Pending), len(encoded), len(list.Text()))
	}
	if serial := list.Pending[0].Serial; serial != strings.Repeat("1", 100)+"…" {
		t.Errorf("the serial is %q", serial)
	}
	if details, err := s.service.ShowControl(t.Context(), []string{"<many-0@example.net>"}); err != nil || len(details.Message.Serial) != 5000 {
		t.Errorf("the serial by itself is %.200q, %v", details.Message.Serial, err)
	}
}

// Anybody can send a checkgroups, so without a good signature it gives way in a full
// list, as an invented newgroup does. One for a hierarchy that the site carries goes last.
func TestInventedCheckgroupsGiveWay(t *testing.T) {
	logged := captureLog(t)
	s := newProposalSite(t, func(o *admission.Options) { o.MaxPendingControls = 4 })
	checkgroups := func(scope string) {
		t.Helper()
		s.offer(transferGroup, "Control: checkgroups "+scope+"\r\n")
	}
	wants := func(want ...string) {
		t.Helper()
		if got := s.pending(); got != strings.Join(want, " ") {
			t.Fatalf("on the review list are %q; want %q", got, want)
		}
	}
	for i := range 8 {
		checkgroups(fmt.Sprintf("invented%d", i))
	}
	wants("invented0", "invented1", "invented2", "invented3")
	// These are in a hierarchy of the site.
	checkgroups("local.new")
	checkgroups("local.other !" + transferGroup)
	wants("local.new", "!"+transferGroup+" local.other", "invented0", "invented1")
	checkgroups("invented " + transferGroup)
	checkgroups("local !" + transferGroup)
	wants("invented "+transferGroup, "!"+transferGroup+" local", "local.new", "!"+transferGroup+" local.other")
	checkgroups("invented2 " + transferGroup)
	checkgroups("local")
	checkgroups("invented3 " + transferGroup)
	checkgroups("invented4 " + transferGroup)
	wants("invented "+transferGroup, "!"+transferGroup+" local", "invented2 "+transferGroup, "local")
	// There is always room for one with a good signature, and for a carried group.
	s.checker.verdict = keyOff
	s.offer(transferGroup, "Control: checkgroups signed\r\n"+signatureHeader)
	s.checker.verdict = controlkeys.Verdict{}
	s.offer(transferGroup, "Control: rmgroup "+transferGroup+"\r\n")
	wants("signed", transferGroup, "invented "+transferGroup, "!"+transferGroup+" local")
	if n := logged.count("pending control list full"); n != 1 {
		t.Errorf("%d warnings of a full list in less than a minute; want one\n%s", n, logged.data.String())
	}
}

// What waits is about carried groups once the operator adds them, and does not go for a
// message about others.
func TestWhatWaitsYieldsByTheGroupsOfNow(t *testing.T) {
	s := newReviewSite(t, 3)
	s.carry("comp.lang.go")
	send := func(scope string) {
		t.Helper()
		s.acceptCheckgroups("<"+scope+"@example.net>", "checkgroups "+scope, time.Unix(1740000000, 0), scope+".a\tx\r\n")
	}
	send("de")
	send("invented0")
	s.carry("de.a")
	send("invented1")
	send("comp.new")
	send("comp.newer")
	list, err := s.service.ListControls(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, control := range list.Pending {
		got = append(got, control.Scope)
	}
	if want := []string{"de", "comp.new", "comp.newer"}; !slices.Equal(got, want) {
		t.Errorf("on the review list are %q; want %q", got, want)
	}
}

// The room for the lists of groups is shared too, and invented ones leave it first.
func TestInventedCheckgroupsGiveTheirRoom(t *testing.T) {
	logged := captureLog(t)
	s := openReviewSite(t, t.TempDir())
	s.checkgroupsCap = 10_000
	s.start(100)
	s.carry("comp.lang.go")
	send := func(scope string) {
		t.Helper()
		s.acceptCheckgroups("<"+strings.Fields(scope)[0]+"@example.net>", "checkgroups "+scope, time.Unix(1740000000, 0), scope+"."+strings.Repeat("x", 3000)+"\tx\r\n")
	}
	pending := func() (scopes []string) {
		t.Helper()
		controls, err := s.controls.PendingControls(t.Context(), 0)
		if err != nil {
			t.Fatal(err)
		}
		return slices.Collect(func(yield func(string) bool) {
			for _, control := range controls {
				if !yield(control.Scope) {
					return
				}
			}
		})
	}
	for i := range 5 {
		send(fmt.Sprintf("invented%d", i))
	}
	if got := pending(); !slices.Equal(got, []string{"invented0", "invented1", "invented2"}) {
		t.Fatalf("pending are %q", got)
	}
	s.advance(time.Minute)
	send("comp")
	if got := pending(); !slices.Equal(got, []string{"comp", "invented0", "invented1"}) {
		t.Fatalf("pending are %q", got)
	}
	if n := logged.count("pending checkgroups exceed their size cap, one that anybody can have made up went for another"); n != 1 {
		t.Errorf("%d warnings; want one\n%s", n, logged.data.String())
	}
}
