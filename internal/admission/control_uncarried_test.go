package admission_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articles/articlestest"
	"github.com/isotopp/gonn/internal/controlkeys"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/pgpcontrol"
	"github.com/isotopp/gonn/internal/site"
)

// gateChecker finds the same of every message, and may be used from many
// goroutines. With a gate, each check says on running that it runs, and ends
// when the gate lets it.
type gateChecker struct {
	verdict controlkeys.Verdict
	// uncovered are names that no key is good for.
	uncovered string
	running   chan string
	gate      chan struct{}

	mu      sync.Mutex
	checked int
}

func (c *gateChecker) Check(article []byte, _ controlkeys.Names) controlkeys.Verdict {
	if !strings.Contains(string(article), "\nX-PGP-Sig: ") {
		return controlkeys.Verdict{Result: pgpcontrol.Result{Outcome: pgpcontrol.Unsigned}}
	}
	c.mu.Lock()
	c.checked++
	c.mu.Unlock()
	if c.gate != nil {
		c.running <- "running"
		<-c.gate
	}
	return c.verdict
}

func (c *gateChecker) Again(verdict controlkeys.Verdict, _ controlkeys.Names) controlkeys.Verdict {
	return verdict
}

func (c *gateChecker) CanCover(names controlkeys.Names) bool {
	return !slices.Contains(names.Groups, c.uncovered)
}

func (c *gateChecker) checks() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.checked
}

// signedNow is a genuine verdict of a message signed at the time of the site.
func (s *transferSite) signedNow() controlkeys.Verdict {
	verdict := genuine
	verdict.SignedAt = s.now
	return verdict
}

// checkedBy has the site check control messages with checker. It saves the
// catalogue too: a genuine message has no effect while the file differs.
func (s *transferSite) checkedBy(checker admission.ControlChecker) {
	s.t.Helper()
	if _, err := s.service.SetGroup([]string{"local.saved", "false"}, true); err != nil {
		s.t.Fatal(err)
	}
	s.service.PublishControlChecks(admission.ControlChecks{Checker: checker})
}

const signatureHeader = "X-PGP-Sig: 1 Control AAAA =AAAA\r\n"

// control is the headers of a signed control message.
func (s *transferSite) control(command string) string {
	return s.date("Date", 0) + "Control: " + command + "\r\n" + signatureHeader
}

const notCarried = "article has no carried newsgroup"

// A genuine message that names only groups which nobody carries is filed in the
// group of its command, applied, and offered by the groups that it names. Its
// signature is checked once.
func TestGenuineMessagesForUncarriedGroupsAreFiled(t *testing.T) {
	offered := &offers{}
	s := newTransferSiteWith(t, t.TempDir(), articles.Options{}, offered)
	checker := &gateChecker{verdict: s.signedNow()}
	s.checkedBy(checker)
	for i, test := range []struct{ command, group, body string }{
		{"newgroup comp.new", "comp.new", "body\r\n"},
		{"rmgroup comp.gone", "comp.new,comp.gone", "body\r\n"},
		{"checkgroups humanities #1", "humanities.misc", "humanities.misc\tMisc\r\n"},
	} {
		if i == 1 {
			// It is carried since the first message.
			test.group = "comp.gone"
		}
		id := fmt.Sprintf("<genuine-%d@example.net>", i)
		raw := strings.Replace(transferArticle(test.group, id, s.control(test.command)), "body\r\n", test.body, 1)
		if got, err := s.fileRaw(id, raw); got != counters.TransferAccepted || err != nil {
			t.Fatalf("%s: %v, %v", test.command, got, err)
		}
		command, _, _ := strings.Cut(test.command, " ")
		if got := s.filedIn(id); !slices.Equal(got, []string{"control." + command}) {
			t.Errorf("%s is filed in %q", test.command, got)
		}
		if len(offered.newsgroups) != i+1 || offered.newsgroups[i] != test.group {
			t.Errorf("offered by %q, want %q at last", offered.newsgroups, test.group)
		}
		if checker.checks() != i+1 {
			t.Errorf("%d checks after %d messages", checker.checks(), i+1)
		}
	}
	for _, name := range []string{"comp.new", "humanities.misc"} {
		if _, found := s.service.Groups().Lookup(name); !found {
			t.Errorf("%s is not carried", name)
		}
	}
	if got := s.service.Counters(); got.Accepted != 3 || got.ControlChecks.Applied != 3 {
		t.Errorf("counters %+v", got)
	}
}

// Any other message is rejected as every article without a carried group: with
// the same answer and entry in history, and without a line in the log. A newgroup
// for a new group goes on the review list, unless it is forged.
func TestOtherMessagesForUncarriedGroupsAreRejected(t *testing.T) {
	for name, test := range map[string]struct {
		headers string // after the date
		verdict controlkeys.Verdict
		checks  int
		listed  string // the signature on the review list
	}{
		"forged":            {"Control: newgroup comp.new\r\n" + signatureHeader, forged, 1, ""},
		"unknown key":       {"Control: newgroup comp.new\r\n" + signatureHeader, unknown, 1, "unknown key: no key C25D3AD3B88DA9C1"},
		"key off":           {"Control: newgroup comp.new\r\n" + signatureHeader, keyOff, 1, "key switched off: key K is switched off"},
		"wrong hierarchy":   {"Control: newgroup comp.new\r\n" + signatureHeader, otherKey, 1, "wrong hierarchy: key K is only for comp.*"},
		"cannot be checked": {"Control: newgroup comp.new\r\n" + signatureHeader, unchecked, 1, "cannot be checked: the key has only 512 bits"},
		"unsigned":          {"Control: newgroup comp.new\r\n", genuine, 0, "unsigned"},
		"no key for it":     {"Control: newgroup local.new\r\n" + signatureHeader, genuine, 0, "cannot be checked: no key that is on is for this group"},
		"carried group":     {"Control: newgroup " + transferGroup + " moderated\r\n", genuine, 0, ""},
		"rmgroup":           {"Control: rmgroup comp.new\r\n", genuine, 0, ""},
		"checkgroups":       {"Control: checkgroups comp\r\n", genuine, 0, ""},
		"cancel":            {"Control: cancel <x@example.net>\r\n" + signatureHeader, genuine, 0, ""},
		"no group":          {"Control: newgroup\r\n" + signatureHeader, genuine, 0, ""},
		"control group":     {"Control: newgroup control.cancel\r\n" + signatureHeader, genuine, 0, ""},
		"no list":           {"Control: checkgroups comp #x\r\n" + signatureHeader, genuine, 0, ""},
		"no control":        {signatureHeader, genuine, 0, ""},
	} {
		t.Run(name, func(t *testing.T) {
			logged := captureLog(t)
			s := newTransferSite(t)
			checker := &gateChecker{verdict: test.verdict, uncovered: "local.new"}
			s.checkedBy(checker)
			const id = "<other@example.net>"
			if got, err := s.fileIn("comp.new", id, s.date("Date", 0)+test.headers); got != counters.TransferRejected || err == nil || err.Error() != notCarried {
				t.Fatalf("%v, %v; want rejected as not carried", got, err)
			}
			if known, article := articlestest.Lookup(t, s.history, id); !known || article != nil {
				t.Errorf("known %v, article %+v; want history without a body", known, article)
			}
			if checker.checks() != test.checks {
				t.Errorf("%d checks, want %d", checker.checks(), test.checks)
			}
			list, err := s.service.ListControls(t.Context(), nil)
			var listed string
			for _, control := range list.Pending {
				listed += control.Signature.String()
			}
			if err != nil || listed != test.listed {
				t.Errorf("the review list has %q, %v; want %q", listed, err, test.listed)
			}
			if text := logged.data.String(); text != "" {
				t.Errorf("logged %s", text)
			}
		})
	}
}

// A signed message counts by its signature, but only if a key that is on is for
// its groups.
func TestOnlyMessagesForAKeyAreCounted(t *testing.T) {
	s := newTransferSite(t)
	s.checkedBy(&gateChecker{verdict: unknown, uncovered: "local.new"})
	for _, group := range []string{"comp.new", "local.new"} {
		headers := s.date("Date", 0) + "Control: newgroup " + group + "\r\n" + signatureHeader
		if got, err := s.fileIn(group, "<"+group+"@example.net>", headers); got != counters.TransferRejected {
			t.Fatalf("%s: %v, %v", group, got, err)
		}
	}
	states := s.service.Counters().ControlChecks.States
	if got := states[slices.Index(controlkeys.States[:], controlkeys.UnknownKey)]; got != 1 {
		t.Errorf("%d messages with an unknown key, want 1: %v", got, states)
	}
}

// The signature of an article that is rejected anyway is not checked.
func TestCheapChecksComeFirst(t *testing.T) {
	s := newTransferSite(t)
	checker := &gateChecker{verdict: s.signedNow()}
	s.checkedBy(checker)
	settings := site.DefaultArticleSettings()
	settings.MaxBytes = 2 << 20
	s.service.PublishArticles(settings)
	signed := func(ahead time.Duration) string {
		return s.date("Date", ahead) + "Control: newgroup comp.new\r\n" + signatureHeader
	}
	good := transferArticle("comp.new", "<cheap@example.net>", signed(0))
	for reason, raw := range map[string]string{
		"older than the posting cutoff": transferArticle("comp.new", "<cheap@example.net>", signed(-settings.HistoryWindow-time.Second)),
		"24 hours in the future":        transferArticle("comp.new", "<cheap@example.net>", signed(48*time.Hour)),
		"exceeds the size limit":        good + strings.Repeat("x", 2<<20) + "\r\n",
		notCarried:                      good + strings.Repeat("x", 1<<20) + "\r\n", // Larger than the buffer.
		"already names this site":       strings.Replace(good, "Path: ", "Path: news.example!", 1),
		"differs from offer":            strings.Replace(good, "<cheap@", "<other@", 1),
		"invalid From":                  strings.Replace(good, "<poster@example.net>", "", 1),
	} {
		if got, err := s.fileRaw("<cheap@example.net>", raw); got == counters.TransferAccepted || err == nil || !strings.Contains(err.Error(), reason) {
			t.Errorf("%v, %v; want %q", got, err, reason)
		}
	}
	// Checks that are off, no key that is on, or no check at all.
	for _, checks := range []admission.ControlChecks{{Checker: checker, Err: errors.New("switched off")}, {}} {
		s.service.PublishControlChecks(checks)
		if got, err := s.fileRaw("<cheap@example.net>", good); got != counters.TransferRejected || err.Error() != notCarried {
			t.Errorf("without a check: %v, %v", got, err)
		}
	}
	if checker.checks() != 0 {
		t.Errorf("%d checks, want none", checker.checks())
	}
}

// While one peer's copy of a message is checked, another's is put off, and
// then it is known: it is checked and filed once.
func TestTwoCopiesAreCheckedOnce(t *testing.T) {
	s := newTransferSite(t)
	checker := &gateChecker{verdict: s.signedNow(), running: make(chan string, 1), gate: make(chan struct{})}
	s.checkedBy(checker)
	const id = "<copies@example.net>"
	_, release := s.service.Offer(t.Context(), id, true)
	done := make(chan counters.TransferDisposition)
	go func() {
		got, _ := s.fileIn("comp.new", id, s.control("newgroup comp.new"))
		release()
		done <- got
	}()
	<-checker.running
	if got, _, pending := s.service.OfferTransfer(t.Context(), id, true); got != counters.TransferDeferred || !pending {
		t.Errorf("second copy: %v, pending %v", got, pending)
	}
	close(checker.gate)
	if got := <-done; got != counters.TransferAccepted {
		t.Fatalf("first copy: %v", got)
	}
	if got := s.offer(id); got != counters.TransferRefused {
		t.Errorf("second copy afterwards: %v", got)
	}
	if checker.checks() != 1 {
		t.Errorf("%d checks, want one", checker.checks())
	}
}
