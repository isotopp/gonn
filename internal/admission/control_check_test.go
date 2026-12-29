package admission_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"gonn/internal/admission"
	"gonn/internal/checkgroups"
	"gonn/internal/controlkeys"
	"gonn/internal/counters"
	"gonn/internal/pgpcontrol"
)

// fakeChecker stands in for the keys and GnuPG. It answers with the next of
// its verdicts and keeps what it was asked. With during, it calls that while
// it checks.
type fakeChecker struct {
	verdicts []controlkeys.Verdict
	names    []controlkeys.Names
	articles []string
	during   func()
	// again, if set, answers Again, which otherwise finds the same.
	again func(controlkeys.Verdict, controlkeys.Names) controlkeys.Verdict
}

func (c *fakeChecker) Check(_ context.Context, article []byte, names controlkeys.Names) controlkeys.Verdict {
	c.names = append(c.names, names)
	c.articles = append(c.articles, string(article))
	if c.during != nil {
		c.during()
	}
	verdict := c.verdicts[0]
	c.verdicts = c.verdicts[1:]
	return verdict
}

func (c *fakeChecker) Again(verdict controlkeys.Verdict, names controlkeys.Names) controlkeys.Verdict {
	if c.again != nil {
		return c.again(verdict, names)
	}
	return verdict
}

func (*fakeChecker) Look([]byte) (controlkeys.Verdict, bool) { return controlkeys.Verdict{}, false }

func (*fakeChecker) CanCover(controlkeys.Names) bool { return true }

const checkedKey = "8E181BEF0BE638962C1A5C98FAFE7B550C18C8B7"

// The verdicts of the stand-in, one for each state.
var (
	genuine   = controlkeys.Verdict{Result: pgpcontrol.Result{Outcome: pgpcontrol.Good, Fingerprint: checkedKey}, Key: controlkeys.Key{Enabled: true}, Covers: true}
	keyOff    = controlkeys.Verdict{Result: pgpcontrol.Result{Outcome: pgpcontrol.Good, Fingerprint: checkedKey, Reason: "key K is switched off"}, Covers: true}
	otherKey  = controlkeys.Verdict{Result: pgpcontrol.Result{Outcome: pgpcontrol.Good, Fingerprint: checkedKey, Reason: "key K is only for comp.*"}, Key: controlkeys.Key{Enabled: true}}
	unknown   = controlkeys.Verdict{Result: pgpcontrol.Result{Outcome: pgpcontrol.UnknownKey, Reason: "no key C25D3AD3B88DA9C1"}}
	unchecked = controlkeys.Verdict{Result: pgpcontrol.Result{Reason: "the program took longer than 3s"}}
	unsigned  = controlkeys.Verdict{Result: pgpcontrol.Result{Outcome: pgpcontrol.Unsigned, Reason: "no X-PGP-Sig"}}
	forged    = controlkeys.Verdict{Result: pgpcontrol.Result{Outcome: pgpcontrol.Bad, Reason: "the signature does not fit the article"}}
)

// newCheckedSite is a review site whose checker gives the verdicts.
func newCheckedSite(t *testing.T, verdicts ...controlkeys.Verdict) (*reviewSite, *fakeChecker) {
	t.Helper()
	s := newReviewSite(t, 100)
	checker := &fakeChecker{verdicts: verdicts}
	s.service.PublishControlChecks(admission.ControlChecks{Checker: checker, GnuPG: "1.4.23"})
	return s, checker
}

func checkedCount(s *reviewSite, state controlkeys.State) int64 {
	return s.service.Counters().ControlChecks.States[slices.Index(controlkeys.States[:], state)]
}

// Each state is listed in its words, with what helps the operator, and is
// counted. A bad signature is logged and not listed.
func TestControlListSaysWhatTheSignatureIs(t *testing.T) {
	for _, test := range []struct {
		name    string
		verdict controlkeys.Verdict
		state   controlkeys.State
		text    string
		json    string
	}{
		{"unsigned", unsigned, controlkeys.Unsigned, "unsigned", `{"state":"unsigned"}`},
		{"unknown key", unknown, controlkeys.UnknownKey, "unknown key: no key C25D3AD3B88DA9C1",
			`{"state":"unknown key","reason":"no key C25D3AD3B88DA9C1"}`},
		{"wrong hierarchy", otherKey, controlkeys.WrongHierarchy, "wrong hierarchy: key K is only for comp.*",
			`{"state":"wrong hierarchy","key":"` + checkedKey + `","reason":"key K is only for comp.*"}`},
		{"unchecked", unchecked, controlkeys.CannotBeChecked, "cannot be checked: the program took longer than 3s",
			`{"state":"cannot be checked","reason":"the program took longer than 3s"}`},
		{"key off", keyOff, controlkeys.KeySwitchedOff, "key switched off: key K is switched off",
			`{"state":"key switched off","key":"` + checkedKey + `","reason":"key K is switched off"}`},
		{"good, from another time", genuine, controlkeys.GoodSignature,
			"good signature: key " + checkedKey + ", but not applied: it was signed at 0001-01-01T00:00:00Z, longer ago than articles.history-window",
			`{"state":"good signature","key":"` + checkedKey + `","reason":"key ` + checkedKey + `, but not applied: it was signed at 0001-01-01T00:00:00Z, longer ago than articles.history-window"}`},
		{"bad", forged, controlkeys.BadSignature, "", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			logged := captureLog(t)
			s, _ := newCheckedSite(t, test.verdict)
			s.acceptControl("<ng@example.net>", "newgroup local.test", nil, lines("For your newsgroups file:", "local.test\tA test"))
			want := "pending: 0 of at most 100\n"
			if test.text != "" {
				want = "pending: 1 of at most 100\n<ng@example.net>\tnewgroup local.test\t" + test.text + "\tA test\n"
			}
			if got := s.list(); got != want {
				t.Errorf("list = %q, want %q", got, want)
			}
			list, err := s.service.ListControls(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, listed := range list.Pending {
				if got, err := json.Marshal(listed.Signature); err != nil || string(got) != test.json {
					t.Errorf("JSON %s, %v; want %s", got, err, test.json)
				}
			}
			if checkedCount(s, test.state) != 1 {
				t.Errorf("counts %v, want one %q", s.service.Counters().ControlChecks.States, test.state)
			}
			const line = `level=WARN msg="group control message with a bad signature, not listed" message-id=<ng@example.net> ` +
				`command=newgroup group=local.test reason="the signature does not fit the article"`
			if got, want := logged.count(line), map[bool]int{true: 1}[test.text == ""]; got != want {
				t.Errorf("%d warnings of a bad signature, want %d:\n%s", got, want, logged.data.String())
			}
		})
	}
}

// Only a message that would be listed is checked, with the whole article and
// the names that it is about.
func TestOnlyControlsThatMatterAreChecked(t *testing.T) {
	s, checker := newCheckedSite(t, unsigned, unsigned)
	s.carry("local.carried")
	s.accept("<1@example.net>", "newgroup local.carried")
	s.accept("<2@example.net>", "rmgroup local.absent")
	s.accept("<3@example.net>", "newgroup control.cancel")
	s.accept("<4@example.net>", "cancel <other@example.net>")
	s.accept("<5@example.net>", "newgroup")
	day := time.Unix(1740000000, 0)
	s.acceptCheckgroups("<6@example.net>", "checkgroups comp #x", day, "comp.lang.go\tGo\r\n")
	if len(checker.names) != 0 {
		t.Fatalf("checked %v", checker.names)
	}
	s.accept("<7@example.net>", "rmgroup local.carried")
	// The scope of a checkgroups that names none is that of its groups.
	s.acceptCheckgroups("<8@example.net>", "checkgroups", day, "comp.lang.go\tGo\r\ncomp.lang.c\tC\r\n")
	scope, err := checkgroups.ParseScope("comp")
	if err != nil {
		t.Fatal(err)
	}
	if len(checker.names) != 2 || !slices.Equal(checker.names[0].Groups, []string{"local.carried"}) ||
		len(checker.names[0].Scope.Hierarchies()) != 0 ||
		!slices.Equal(checker.names[1].Groups, []string{"comp.lang.c", "comp.lang.go"}) || checker.names[1].Scope.String() != scope.String() {
		t.Fatalf("checked %+v", checker.names)
	}
	if !strings.HasSuffix(checker.articles[1], "\r\n\r\ncomp.lang.go\tGo\r\ncomp.lang.c\tC\r\n") {
		t.Fatalf("checked the article %q", checker.articles[1])
	}
	// Once a serial is applied, a replay is not worth a check.
	checker.verdicts = []controlkeys.Verdict{unsigned}
	s.acceptCheckgroups("<9@example.net>", "checkgroups comp #9", day.Add(time.Hour), "comp.lang.go\tGo\r\n")
	s.review("<9@example.net>", true)
	s.acceptCheckgroups("<10@example.net>", "checkgroups comp #8", day.Add(time.Hour), "comp.lang.go\tGo\r\n")
	if len(checker.names) != 3 {
		t.Fatalf("%d checks, want 3", len(checker.names))
	}
}

// A message never replaces one with a better signature, however new it says
// it is, and one with a better signature always gets the place.
func TestABetterSignatureKeepsItsPlace(t *testing.T) {
	logged := captureLog(t)
	s, _ := newCheckedSite(t, unknown, unsigned, unchecked, otherKey, unknown, genuine, keyOff, unsigned, otherKey, unsigned)
	waits := func(id string) {
		t.Helper()
		if got := s.list(); !strings.Contains(got, id) {
			t.Fatalf("%s does not wait:\n%s", id, got)
		}
	}
	const message = "one with a better signature waits"
	s.accept("<unknown@example.net>", "newgroup local.a")
	s.accept("<stranger@example.net>", "newgroup local.a moderated")
	waits("<unknown@example.net>")
	if logged.count(message) != 1 || logged.count("message-id=<stranger@example.net> command=newgroup group=local.a signature=unsigned") != 1 {
		t.Fatalf("log:\n%s", logged.data.String())
	}
	s.accept("<unchecked@example.net>", "newgroup local.a") // Of the same rank, and newer.
	waits("<unchecked@example.net>")
	s.accept("<other@example.net>", "newgroup local.a")
	waits("<other@example.net>")
	s.accept("<unknown2@example.net>", "newgroup local.a")
	waits("<other@example.net>")
	s.accept("<genuine@example.net>", "newgroup local.a")
	s.accept("<off@example.net>", "newgroup local.a")
	waits("<genuine@example.net>")

	day := time.Unix(1740000000, 0)
	s.acceptCheckgroups("<large@example.net>", "checkgroups comp #999", day, "comp.a\tA\r\n")
	s.acceptCheckgroups("<signed@example.net>", "checkgroups comp #5", day, "comp.a\tA\r\n")
	s.acceptCheckgroups("<larger@example.net>", "checkgroups comp #1000", day.Add(time.Hour), "comp.a\tA\r\n")
	waits("<signed@example.net>")
	if got := s.list(); !strings.HasPrefix(got, "pending: 2 of ") {
		t.Fatalf("list:\n%s", got)
	}
}

// The check holds no lock: the catalogue can be read and changed meanwhile. A
// message that no longer matters afterwards is not listed.
func TestCheckHoldsNoLock(t *testing.T) {
	s, checker := newCheckedSite(t, unsigned)
	checker.during = func() {
		_ = s.service.Groups()
		s.carry("local.test")
	}
	s.accept("<ng@example.net>", "newgroup local.test")
	if got := s.list(); got != "pending: 0 of at most 100\n" {
		t.Fatalf("list = %q", got)
	}
}

// The check goes on after the session has ended, since the article will not
// come again.
func TestCheckOutlivesTheSession(t *testing.T) {
	s, _ := newCheckedSite(t)
	s.service.PublishControlChecks(admission.ControlChecks{Checker: contextChecker{}})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	parsed := parsedControl("<ng@example.net>", "newgroup local.test")
	s.service.Finish(ctx, admission.Article{Parsed: parsed}, admission.Committed{Result: counters.TransferAccepted})
	if got := s.list(); !strings.Contains(got, "\tunsigned\n") {
		t.Fatalf("list = %q", got)
	}
}

// contextChecker finds messages unsigned while its context lasts.
type contextChecker struct{}

func (contextChecker) Check(ctx context.Context, _ []byte, _ controlkeys.Names) controlkeys.Verdict {
	if ctx.Err() != nil {
		return unchecked
	}
	return unsigned
}

func (contextChecker) Again(verdict controlkeys.Verdict, _ controlkeys.Names) controlkeys.Verdict {
	return verdict
}

func (contextChecker) Look([]byte) (controlkeys.Verdict, bool) { return controlkeys.Verdict{}, false }

func (contextChecker) CanCover(controlkeys.Names) bool { return true }

// A checkgroups script says what the signature is before the change lines.
func TestCheckgroupsScriptNamesTheSignature(t *testing.T) {
	s, _ := newCheckedSite(t, otherKey)
	s.acceptCheckgroups("<cg@example.net>", "checkgroups comp #1", time.Unix(1740000000, 0), "comp.a\tA\r\n")
	if script := s.script("<cg@example.net>"); !strings.Contains(script, "\n# Signature: wrong hierarchy: key K is only for comp.*\n") {
		t.Fatalf("script:\n%s", script)
	}
}

// Whatever the check finds, the article is accepted, and its transfer gets
// the same answer.
func TestCheckDoesNotChangeAdmission(t *testing.T) {
	s := newTransferSite(t)
	s.service.PublishControlChecks(admission.ControlChecks{Checker: &fakeChecker{verdicts: []controlkeys.Verdict{forged, unsigned}}})
	for _, id := range []string{"<forged@example.net>", "<unsigned@example.net>"} {
		if got, err := s.file(id, s.date("Date", 0)+"Control: newgroup local.new\r\n"); got != counters.TransferAccepted || err != nil {
			t.Fatalf("%s: %v, %v", id, got, err)
		}
	}
	if got := s.service.Counters(); got.Accepted != 2 {
		t.Fatalf("%d accepted, want 2", got.Accepted)
	}
}

// The counters say whether messages can be checked, also before the daemon
// has said how.
func TestCountersSayWhetherControlsAreChecked(t *testing.T) {
	s := newReviewSite(t, 10)
	if got := s.service.Counters().ControlChecks; got.Ready || got.Reason == "" {
		t.Fatalf("without a checker: %+v", got)
	}
	s.service.PublishControlChecks(admission.ControlChecks{Checker: contextChecker{}, Err: errors.New("no key is switched on")})
	if got := s.service.Counters().ControlChecks; got.Ready || got.Reason != "no key is switched on" {
		t.Fatalf("without a key: %+v", got)
	}
	s.service.PublishControlChecks(admission.ControlChecks{Checker: contextChecker{}, GnuPG: "1.4.23"})
	if got := s.service.Counters().ControlChecks; !got.Ready || got.GnuPG != "1.4.23" || got.Reason != "" {
		t.Fatalf("ready: %+v", got)
	}
}
