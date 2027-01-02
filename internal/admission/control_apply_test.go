package admission_test

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/controlkeys"
)

// signedAt is a verdict for a message that was signed at that time.
func signedAt(verdict controlkeys.Verdict, at time.Time) controlkeys.Verdict {
	verdict.SignedAt = at.UTC()
	return verdict
}

// signedSite is a review site that gets signed messages.
type signedSite struct {
	*reviewSite
	checker *fakeChecker
	// begin is the time that the seconds of send count from.
	begin time.Time
	sent  int
}

func newSignedSite(t *testing.T, carried ...string) *signedSite {
	t.Helper()
	s, checker := newCheckedSite(t)
	for _, name := range carried {
		s.carry(name)
	}
	return &signedSite{reviewSite: s, checker: checker, begin: s.clock().Add(-time.Hour)}
}

// take passes on a message with the verdict given.
func (s *signedSite) take(verdict controlkeys.Verdict, control, body string) (id string) {
	s.t.Helper()
	s.sent++
	id = fmt.Sprintf("<%d@example.net>", s.sent)
	s.checker.verdicts = append(s.checker.verdicts, verdict)
	s.acceptControl(id, control, []string{"X-PGP-Sig: 1 Control"}, body)
	return id
}

// send passes on a genuine message that was signed so many seconds after the
// beginning.
func (s *signedSite) send(second int, control, body string) (id string) {
	s.t.Helper()
	return s.take(signedAt(genuine, s.begin.Add(time.Duration(second)*time.Second)), control, body)
}

// names lists the carried groups, with an m for a moderated one.
func (s *signedSite) names() string {
	var names []string
	for _, group := range s.service.Groups().Entries() {
		name := group.Name
		if group.Moderated {
			name += "/m"
		}
		names = append(names, name)
	}
	return strings.Join(names, " ")
}

func (s *signedSite) wantNames(want string) {
	s.t.Helper()
	if got := s.names(); got != want {
		s.t.Fatalf("carried %q, want %q", got, want)
	}
	catalogue, err := admission.ReadGroups(s.dir)
	if err != nil || !catalogue.Equal(s.service.Groups()) {
		s.t.Fatalf("groups.yaml has another catalogue, %v:\n%s", err, s.groupFile())
	}
}

func (s *signedSite) results() (applied, older int64) {
	checks := s.service.Counters().ControlChecks
	return checks.Applied, checks.Older
}

// remembered is all that is known of the applied messages.
func (s *signedSite) remembered() string {
	s.t.Helper()
	serials, err := s.controls.AppliedCheckgroups(s.t.Context())
	if err != nil {
		s.t.Fatal(err)
	}
	names, scopes, err := s.controls.ControlsNotBefore(s.t.Context(), time.Unix(0, 1))
	if err != nil {
		s.t.Fatal(err)
	}
	return fmt.Sprint(serials, names, scopes)
}

const deList = "de.new\tNew\r\nde.first\tOther text\r\nde.talk\tTalk (Moderated)\r\n" +
	"de.hash\t# no description for group apply\r\nde.latin\tGr\xfc\xdfe\r\n"

// A genuine message leaves the same catalogue, group file, creation times and
// memory as an approval by hand, or the script, of the same message.
func TestGenuineMessagesEqualAnApproval(t *testing.T) {
	for _, test := range []struct{ name, control, body, carried string }{
		{"new group", "newgroup de.new moderated", lines("For your newsgroups file:", "de.new\tNew (Moderated)"),
			"de.first de.new/m de.old de.talk local.a"},
		{"changed group", "newgroup de.first moderated", lines("For your newsgroups file:", "de.first\tNew text (Moderated)"),
			"de.first/m de.old de.talk local.a"},
		{"removed group", "rmgroup de.old", "", "de.first de.talk local.a"},
		{"list", "checkgroups de #7", deList, "de.first de.hash de.latin de.new de.talk/m local.a"},
		{"list without a serial", "checkgroups", deList, "de.first de.hash de.latin de.new de.talk/m local.a"},
	} {
		t.Run(test.name, func(t *testing.T) {
			carried := []string{"de.first", "de.old", "de.talk", "local.a"}
			byHand, genuineSite := newSignedSite(t, carried...), newSignedSite(t, carried...)
			// The same key, but it is off, so the message waits.
			id := byHand.take(signedAt(keyOff, byHand.begin), test.control, test.body)
			if strings.HasPrefix(test.control, "checkgroups") {
				_, change, _ := strings.Cut(byHand.script(id), "<<'EOF'\n")
				change, _, _ = strings.Cut(change, "EOF\n")
				if _, err := byHand.service.ApplyGroups([]string{change}); err != nil {
					t.Fatal(err)
				}
				byHand.review(id, true)
			} else if _, err := byHand.service.ReviewControl(t.Context(), []string{id}, true); err != nil {
				t.Fatal(err)
			}

			genuineSite.advance(time.Second)
			genuineSite.send(0, test.control, test.body)
			genuineSite.wantNames(test.carried)
			if got, want := genuineSite.groupFile(), byHand.groupFile(); got != want {
				t.Errorf("group file\n%s\nafter an approval\n%s", got, want)
			}
			want := byHand.creations()
			for name, creation := range want {
				// Only a script does not say whose list it was.
				if _, before := map[string]bool{"de.first": true, "de.old": true, "de.talk": true, "local.a": true}[name]; !before {
					creation.Creator = "Hierarchy Admin <admin@example.net>"
					want[name] = creation
				}
			}
			if got := genuineSite.creations(); !reflect.DeepEqual(got, want) {
				t.Errorf("creations %v\nafter an approval %v", got, want)
			}
			if got, want := genuineSite.remembered(), byHand.remembered(); got != want {
				t.Errorf("remembered %s\nafter an approval %s", got, want)
			}
			if got := genuineSite.list(); !strings.HasPrefix(got, "pending: 0 of ") || got != byHand.list() {
				t.Errorf("list %q\nafter an approval %q", got, byHand.list())
			}
		})
	}
}

// What was signed first has no effect if it comes last, whatever the two
// messages are.
func TestReplaysChangeNothing(t *testing.T) {
	type step struct {
		signed        int
		control, body string
		carried       string // Afterwards.
		older         bool
	}
	const add, remove, list = "newgroup de.x", "rmgroup de.x", "checkgroups de"
	const with, without = "de.a\tA\r\nde.x\tX\r\n", "de.a\tA\r\n"
	for _, test := range []struct {
		name  string
		steps []step
	}{
		{"rmgroup, old newgroup", []step{
			{10, add, "", "de.a de.x local.a", false},
			{20, remove, "", "de.a local.a", false},
			{10, add, "", "de.a local.a", true},
			{30, add, "", "de.a de.x local.a", false}}},
		{"newgroup, old rmgroup", []step{
			{20, add, "", "de.a de.x local.a", false},
			{10, remove, "", "de.a de.x local.a", true}}},
		{"newgroup, old newgroup", []step{
			{20, add + " moderated", "", "de.a de.x/m local.a", false},
			{10, add, "", "de.a de.x/m local.a", true}}},
		{"a message that changes nothing counts", []step{
			{20, remove, "", "de.a local.a", false},
			{10, add, "", "de.a local.a", true},
			{30, "newgroup de.a", "", "de.a local.a", false},
			{25, "rmgroup de.a", "", "de.a local.a", true}}},
		{"the same second", []step{
			{10, add, "", "de.a de.x local.a", false},
			{10, remove, "", "de.a de.x local.a", true},
			{20, list, with, "de.a de.x local.a", false},
			{20, list, without, "de.a de.x local.a", true},
			{20, remove, "", "de.a de.x local.a", true}}},
		{"newgroup, old checkgroups", []step{
			{20, add, "", "de.a de.x local.a", false},
			{10, list, "de.a\tA\r\nde.b\tB\r\n", "de.a de.b de.x local.a", false}}},
		{"rmgroup, old checkgroups", []step{
			{20, remove, "", "de.a local.a", false},
			{10, list, with + "de.b\tB\r\n", "de.a de.b local.a", false}}},
		{"rmgroup, old checkgroups with no other change", []step{
			{20, remove, "", "de.a local.a", false},
			{10, list, "de.a\r\nde.x\tX\r\n", "de.a local.a", true}}},
		{"checkgroups, old newgroup", []step{
			{10, add, "", "de.a de.x local.a", false},
			{20, list, without, "de.a local.a", false},
			{10, add, "", "de.a local.a", true},
			{15, "newgroup de.other", "", "de.a local.a", true}}},
		{"checkgroups, old rmgroup", []step{
			{20, list, with, "de.a de.x local.a", false},
			{10, remove, "", "de.a de.x local.a", true}}},
		{"checkgroups, old checkgroups", []step{
			{20, list, with, "de.a de.x local.a", false},
			{10, list, without, "de.a de.x local.a", true}}},
		{"a part, then an old whole", []step{
			{20, "checkgroups de.x", "de.x.one\tOne\r\n", "de.a de.x.one local.a", false},
			{10, list, "de.a\tA\r\nde.b\tB\r\nde.x.two\tTwo\r\n", "de.a de.b de.x.one local.a", false},
			{15, "checkgroups de.x", "de.x.two\tTwo\r\n", "de.a de.b de.x.one local.a", true}}},
		{"the whole, then an old part", []step{
			{20, list, "de.a\tA\r\nde.x.one\tOne\r\n", "de.a de.x.one local.a", false},
			{10, "checkgroups de.x", "de.x.two\tTwo\r\n", "de.a de.x.one local.a", true},
			{30, "checkgroups de.x", "de.x.two\tTwo\r\n", "de.a de.x.two local.a", false}}},
		{"an excluded part", []step{
			{20, "checkgroups de !de.x", without, "de.a local.a", false},
			{10, "newgroup de.x.one", "", "de.a de.x.one local.a", false}}},
		{"serials", []step{
			{10, list + " #5", with, "de.a de.x local.a", false},
			{20, list + " #6", without, "de.a local.a", false},
			{20, list + " #7", with, "de.a local.a", true},             // Signed in the same second.
			{30, list + " #6", with, "de.a de.x local.a", false},       // The same serial, corrected.
			{15, list + " #8", without, "de.a de.x local.a", true},     // A larger serial, but signed before.
			{40, "newgroup de.y", "", "de.a de.x de.y local.a", false}, // Not in the way of the next.
			{50, list + " #10", with + "de.y\tY\r\n", "de.a de.x de.y local.a", false}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			logged := captureLog(t)
			s := newSignedSite(t, "de.a", "local.a")
			var applied, older int64
			for i, step := range test.steps {
				s.send(step.signed, step.control, step.body)
				if got := s.names(); got != step.carried {
					t.Fatalf("step %d, %s signed at %d: carried %q, want %q", i+1, step.control, step.signed, got, step.carried)
				}
				if step.older {
					older++
				} else {
					applied++
				}
				if gotApplied, gotOlder := s.results(); gotApplied != applied || gotOlder != older {
					t.Fatalf("step %d, %s signed at %d: %d applied, %d older; want %d, %d", i+1, step.control, step.signed, gotApplied, gotOlder, applied, older)
				}
			}
			s.wantNames(test.steps[len(test.steps)-1].carried)
			if got := s.list(); !strings.HasPrefix(got, "pending: 0 of ") {
				t.Errorf("a genuine message waits: %s", got)
			}
			if got := logged.count(`level=INFO msg="genuine group control message not applied, a newer one was"`); int64(got) != older {
				t.Errorf("%d lines for %d older messages:\n%s", got, older, logged.data.String())
			}
		})
	}
}

// A checkgroups with a lower serial, or none after one with a serial, has no
// effect although it was signed later (RFC 5537 §5.2.3), until the serial is
// forgotten.
func TestAnOldSerialHoldsBackGenuineMessages(t *testing.T) {
	s := newSignedSite(t, "de.a")
	s.send(10, "checkgroups de #9", "de.a\tA\r\n")
	s.send(20, "checkgroups de #8", "de.b\tB\r\n")
	s.send(30, "checkgroups de", "de.b\tB\r\n")
	s.wantNames("de.a")
	want := "applied checkgroups de #9 signed " + s.begin.Add(10*time.Second).UTC().Format(time.RFC3339) + "\n"
	if got := s.list(); !strings.HasSuffix(got, want) {
		t.Fatalf("list %q lacks %q", got, want)
	}
	if got, err := s.service.ForgetAppliedCheckgroups(t.Context(), []string{"de"}); err != nil || got != strings.Replace(want, "applied", "forgot", 1) {
		t.Fatalf("forget: %q, %v", got, err)
	}
	s.checker.verdicts = nil // The two above were not checked.
	s.send(5, "checkgroups de", "de.b\tB\r\n")
	s.wantNames("de.b")
	if got, err := s.service.ForgetAppliedCheckgroups(t.Context(), []string{"de"}); err != nil || !strings.HasPrefix(got, "forgot checkgroups de signed ") {
		t.Fatalf("forget one without a serial: %q, %v", got, err)
	}
}

// What the operator does by hand is undone by the next genuine message, but not
// by an old one. An approval counts as the last message, also if the key was
// not good for the group.
func TestReplaysDoNotUndoTheOperator(t *testing.T) {
	s := newSignedSite(t, "de.a")
	s.send(10, "checkgroups de", "de.a\tA\r\nde.b\tB\r\n")
	if _, err := s.service.RemoveGroup([]string{"de.b"}); err != nil {
		t.Fatal(err)
	}
	s.send(10, "checkgroups de", "de.a\tA\r\nde.b\tB\r\n")
	s.wantNames("de.a")
	s.send(20, "checkgroups de", "de.a\tA\r\nde.b\tB\r\n")
	s.wantNames("de.a de.b")

	id := s.take(signedAt(otherKey, s.begin.Add(40*time.Second)), "rmgroup de.b", "")
	ctx, named := control.CollectThings(t.Context())
	if _, err := s.service.ReviewControl(ctx, []string{id}, true); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(*named, []string{"de.b"}) {
		t.Errorf("the journal gets the groups %q", *named)
	}
	s.send(30, "newgroup de.b", "")
	s.wantNames("de.a")
	s.send(50, "newgroup de.b", "")
	s.wantNames("de.a de.b")
}

// A genuine message that cannot take effect waits for the operator, who sees
// why, and leaves the catalogue and the memory alone.
func TestGenuineMessagesLeftForReview(t *testing.T) {
	const day = 24 * time.Hour
	for _, test := range []struct {
		name, control, body string
		signed              time.Duration // From now.
		prepare             func(t *testing.T, s *signedSite)
		state, reason       string
	}{
		{"signed in the future", "newgroup de.new", "", day + time.Minute, nil, "good signature", "which is more than 24 hours ahead"},
		{"signed long ago", "rmgroup de.a", "", -11 * day, nil, "good signature", "longer ago than articles.history-window"},
		{"an empty list", "checkgroups de", "", 0, nil, "good signature", "it lists no group"},
		{"a list outside its scope", "checkgroups de", "comp.a\tA\r\n", 0, nil, "good signature", "it lists no group"},
		{"key switched off", "newgroup de.new", "", 0, func(t *testing.T, s *signedSite) {
			// During the check, with a checker that would still say yes.
			s.checker.during = func() {
				s.service.PublishControlChecks(admission.ControlChecks{Checker: &fakeChecker{
					again: func(controlkeys.Verdict, controlkeys.Names) controlkeys.Verdict { return keyOff }}})
			}
		}, "key switched off", "key K is switched off"},
		{"pattern narrowed", "checkgroups de", "de.a\tA\r\nde.new\tNew\r\n", 0, func(t *testing.T, s *signedSite) {
			s.checker.during = func() {
				s.service.PublishControlChecks(admission.ControlChecks{Checker: &fakeChecker{
					again: func(controlkeys.Verdict, controlkeys.Names) controlkeys.Verdict { return otherKey }}})
			}
		}, "wrong hierarchy", "key K is only for comp.*"},
		{"failed write", "checkgroups de", "de.new\tNew\r\n", 0, func(t *testing.T, s *signedSite) {
			// The new file cannot be made. SQLite has its files open already.
			if err := os.Chmod(s.dir, 0500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(s.dir, 0700) })
		}, "good signature", "permission denied"},
		{"edited group file", "newgroup de.new", "", 0, func(t *testing.T, s *signedSite) {
			text := s.groupFile() + "  - name: local.edited\n"
			if err := os.WriteFile(filepath.Join(s.dir, "groups.yaml"), []byte(text), 0600); err != nil {
				t.Fatal(err)
			}
		}, "good signature", "groups.yaml has changes that are not loaded yet"},
	} {
		t.Run(test.name, func(t *testing.T) {
			logged := captureLog(t)
			s := newSignedSite(t, "de.a", "local.a")
			before, creations := s.service.Groups(), s.creations()
			if test.prepare != nil {
				test.prepare(t, s)
			}
			file := s.groupFile()
			id := s.take(signedAt(genuine, s.clock().Add(test.signed)), test.control, test.body)
			if !s.service.Groups().Equal(before) || s.groupFile() != file || !reflect.DeepEqual(s.creations(), creations) {
				t.Fatalf("the catalogue changed: %s\n%s", s.names(), s.groupFile())
			}
			if got := s.remembered(); got != "[] [] []" {
				t.Errorf("remembered %s", got)
			}
			list, err := s.service.ListControls(t.Context(), nil)
			if err != nil || len(list.Pending) != 1 || list.Pending[0].MessageID != id {
				t.Fatalf("list %+v, %v", list, err)
			}
			if got := list.Pending[0].Signature; got.State != test.state || !strings.Contains(got.Reason, test.reason) || got.Key != checkedKey {
				t.Errorf("signature %+v", got)
			}
			want := 0
			if test.state == "good signature" {
				want = 1
			}
			if got := logged.count(`level=WARN msg="genuine group control message not applied, left for review" message-id=` + id); got != want {
				t.Errorf("%d warnings, want %d:\n%s", got, want, logged.data.String())
			}
			if applied, older := s.results(); applied != 0 || older != 0 {
				t.Errorf("counted %d applied, %d older", applied, older)
			}
		})
	}
}

// A message from the future does not hold back later ones, also after the
// operator approved it. One from within a day is applied, as its article is.
func TestSigningTimesAhead(t *testing.T) {
	s := newSignedSite(t, "de.a")
	id := s.take(signedAt(genuine, s.clock().Add(1000*time.Hour)), "newgroup de.b", "")
	if _, err := s.service.ReviewControl(t.Context(), []string{id}, true); err != nil {
		t.Fatal(err)
	}
	s.wantNames("de.a de.b")
	s.advance(time.Minute)
	s.take(signedAt(genuine, s.clock()), "rmgroup de.b", "")
	s.wantNames("de.a")
	s.take(signedAt(genuine, s.clock().Add(23*time.Hour)), "newgroup de.c", "")
	s.wantNames("de.a de.c")
}

// A message that takes effect takes away what waits for the same group or scope
// and is older, or has no point any more. What is newer stays, and so does what
// waits for another group.
func TestAppliedMessagesDropOlderPendingOnes(t *testing.T) {
	logged := captureLog(t)
	s := newSignedSite(t, "de.a", "de.old")
	posted := func(second int) time.Duration { return s.begin.Add(time.Duration(second) * time.Second).Sub(s.clock()) }
	wait := func(second int, control, body string) string {
		// acceptControl dates the article now.
		s.advance(posted(second))
		return s.take(unsigned, control, body)
	}
	older, noPoint := wait(10, "rmgroup de.a", ""), wait(30, "newgroup de.a moderated", "")
	other := wait(10, "newgroup de.wanted", "")
	newer := wait(40, "rmgroup de.old", "")
	list := wait(10, "checkgroups de", "de.z\tZ\r\n")
	narrow := wait(10, "checkgroups de.x", "de.x.z\tZ\r\n")
	s.advance(posted(100))
	waits := func(want ...string) {
		t.Helper()
		got, err := s.service.ListControls(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		ids := map[string]bool{}
		for _, control := range got.Pending {
			ids[control.MessageID] = true
		}
		for _, id := range want {
			if !ids[id] {
				t.Errorf("%s does not wait any more", id)
			}
		}
		if len(ids) != len(want) {
			t.Errorf("%v wait, want %v", ids, want)
		}
	}
	s.send(20, "newgroup de.a moderated", "")
	waits(other, newer, list, narrow)
	if logged.count("changed=de.a no-longer-pending="+older+","+noPoint+" message-id=") != 1 {
		t.Errorf("log:\n%s", logged.data.String())
	}
	s.send(25, "checkgroups de", "de.a\tA\r\n")
	s.wantNames("de.a")
	waits(other, narrow) // de.old is gone, so the rmgroup has no point.
}

// There is one line for each message that is applied, with the names up to a
// bound. It is a warning if a checkgroups removes many groups.
func TestAppliedMessagesAreLogged(t *testing.T) {
	var many []string
	for i := range 30 {
		many = append(many, fmt.Sprintf("de.many.g%02d", i))
	}
	logged := captureLog(t)
	s := newSignedSite(t, append(many, "de.a", "de.old", "comp.a", "local.a")...)
	const applied = `level=INFO msg="genuine group control message applied" command=`
	const removedMany = `level=WARN msg="genuine group control message applied, it removed many groups" command=`
	keep := strings.Join(many, "\r\n") + "\r\n"
	for _, test := range []struct{ control, body, want string }{
		{"newgroup de.b", "", applied + "newgroup group=de.b added=de.b message-id="},
		{"newgroup de.b", "", applied + "newgroup group=de.b changes=none message-id="},
		{"rmgroup de.b", "", applied + "rmgroup group=de.b removed=de.b message-id="},
		{"checkgroups de", keep + "de.a\tA (Moderated)\r\nde.new\tN\r\nde.new2\tN\r\n",
			applied + "checkgroups scope=de added=de.new,de.new2 changed=de.a removed=de.old message-id="},
		{"checkgroups de", strings.Join(many[9:], "\r\n") + "\r\nde.new\r\nde.new2\r\nde.a\tA\r\n",
			removedMany + "checkgroups scope=de changed=de.a removed=" + strings.Join(many[:9], ",") + " message-id="},
		{"checkgroups de", "de.a\tA\r\n", removedMany + "checkgroups scope=de removed=23 message-id="},
		{"checkgroups comp", "comp.b\tB\r\n", removedMany + "checkgroups scope=comp added=comp.b removed=comp.a message-id="},
	} {
		id := s.send(s.sent, test.control, test.body)
		if strings.Contains(test.want, many[0]+",") {
			// Nine are not many yet, of 34.
			test.want = strings.Replace(test.want, removedMany, applied, 1)
		}
		if logged.count(test.want+id+" key="+checkedKey+"\n") != 1 {
			t.Fatalf("no line %q in\n%s", test.want+id, logged.data.String())
		}
	}
	if got := logged.count("group control message"); got != 7 {
		t.Errorf("%d lines, want 7:\n%s", got, logged.data.String())
	}
	s.wantNames("comp.b de.a local.a")
}

// A key past its date counts, but the operator should ask for a new one.
func TestExpiredKeysAreLogged(t *testing.T) {
	logged := captureLog(t)
	s := newSignedSite(t, "local.a")
	const warning = `level=WARN msg="group control message signed with a key past its expiry date, which is used all the same" message-id=`
	s.send(1, "newgroup de.a", "")
	if logged.count(warning) != 0 {
		t.Errorf("a warning about a key that is in order:\n%s", logged.data.String())
	}
	expired := genuine
	expired.KeyExpired = true
	id := s.take(signedAt(expired, s.begin.Add(2*time.Second)), "newgroup de.b", "")
	if logged.count(warning+id+" command=newgroup group=de.b key="+checkedKey+"\n") != 1 || logged.count(warning) != 1 {
		t.Errorf("want one warning for %s in\n%s", id, logged.data.String())
	}
	s.wantNames("de.a de.b local.a")
}

// Nobody signs for the control groups, and a list has no effect outside its
// scope.
func TestGenuineListsStayInTheirScope(t *testing.T) {
	s := newSignedSite(t, "de.a", "de.alt.x", "dev.a", "local.a")
	s.send(10, "checkgroups de !de.alt", "de.b\tB\r\nde.alt.y\tY\r\ndev.b\tB\r\ncontrol.cancel\tC\r\n")
	s.wantNames("de.alt.x de.b dev.a local.a")
	s.send(20, "checkgroups control local", "local.b\tB\r\ncontrol.new\tC\r\n")
	s.wantNames("control.new de.alt.x de.b dev.a local.b")
}

// A key for de.* covers the scope de, but not a local group with that name.
func TestGenuineListsLeaveGroupsOutsideTheKey(t *testing.T) {
	s := newSignedSite(t, "de", "de.a", "de.old")
	s.checker.again = func(verdict controlkeys.Verdict, names controlkeys.Names) controlkeys.Verdict {
		for _, name := range names.Groups {
			verdict.Covers = verdict.Covers && strings.HasPrefix(name, "de.")
		}
		return verdict
	}
	s.send(10, "checkgroups de", "de.a\tA\r\n")
	s.wantNames("de de.a")
}

// Unsigned messages wait as before, and a signed one that would change nothing
// is checked, but not listed if it is not genuine.
func TestOnlyGenuineMessagesTakeEffect(t *testing.T) {
	s := newSignedSite(t, "de.a")
	for i, verdict := range []controlkeys.Verdict{unsigned, unknown, unchecked, keyOff, otherKey, forged} {
		s.take(signedAt(verdict, s.clock()), fmt.Sprintf("newgroup de.n%d", i), "")
		s.take(signedAt(verdict, s.clock()), "newgroup de.a", "")
	}
	s.wantNames("de.a")
	if got := s.list(); !strings.HasPrefix(got, "pending: 5 of ") {
		t.Fatalf("list %s", got)
	}
	if got := s.remembered(); got != "[] [] []" {
		t.Fatalf("remembered %s", got)
	}
}

// Once the metadata store has failed, nothing could be remembered, so nothing
// is applied.
func TestGenuineMessagesNeedTheStore(t *testing.T) {
	logged := captureLog(t)
	s := newSignedSite(t, "de.a")
	if err := s.controls.Close(); err != nil {
		t.Fatal(err)
	}
	s.send(10, "rmgroup de.a", "")
	s.wantNames("de.a")
	if logged.count("genuine group control message not applied, left for review") != 1 {
		t.Fatalf("log:\n%s", logged.data.String())
	}
}
