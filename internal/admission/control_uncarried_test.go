package admission_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gonn/internal/admission"
	"gonn/internal/articles"
	"gonn/internal/articles/articlestest"
	"gonn/internal/controlkeys"
	"gonn/internal/counters"
	"gonn/internal/pgpcontrol"
	"gonn/internal/site"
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

	mu                 sync.Mutex
	now, most, checked int
}

func (c *gateChecker) Check(context.Context, []byte, controlkeys.Names) controlkeys.Verdict {
	c.mu.Lock()
	c.checked++
	c.now++
	c.most = max(c.most, c.now)
	c.mu.Unlock()
	if c.gate != nil {
		c.running <- "running"
		<-c.gate
	}
	c.mu.Lock()
	c.now--
	c.mu.Unlock()
	return c.verdict
}

func (*gateChecker) Look(article []byte) (controlkeys.Verdict, bool) {
	return unsigned, !strings.Contains(string(article), "\r\nX-PGP-Sig: ")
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
	s.service.PublishControlChecks(admission.ControlChecks{Checker: checker, GnuPG: "1.4.23"})
}

const signatureHeader = "X-PGP-Sig: 1 Control AAAA =AAAA\r\n"

// control is the headers of a signed control message.
func (s *transferSite) control(command string) string {
	return s.date("Date", 0) + "Control: " + command + "\r\n" + signatureHeader
}

const notCarried = "article has no carried newsgroup"

// A genuine message that names only groups which nobody carries is filed in the
// group of its command, applied, and offered by the groups that it names. The
// program runs once for it.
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
		"cannot be checked": {"Control: newgroup comp.new\r\n" + signatureHeader, unchecked, 1, "cannot be checked: the program took longer than 3s"},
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

// knownAtOnce is a checker that needs no program to see that it lacks the key.
type knownAtOnce struct{ gateChecker }

func (*knownAtOnce) Look([]byte) (controlkeys.Verdict, bool) { return unknown, true }

// A signed message counts by its signature also if the program is not needed, but
// only if a key that is on is for its groups.
func TestAnUnknownKeyIsCountedWithoutTheProgram(t *testing.T) {
	s := newTransferSite(t)
	s.checkedBy(&knownAtOnce{gateChecker{uncovered: "local.new"}})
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

// The program does not run for an article that is rejected anyway.
func TestCheapChecksComeBeforeTheProgram(t *testing.T) {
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
	// No program, no key that is on, or no check at all.
	for _, checks := range []admission.ControlChecks{{Checker: checker, Err: errors.New("no program")}, {}} {
		s.service.PublishControlChecks(checks)
		if got, err := s.fileRaw("<cheap@example.net>", good); got != counters.TransferRejected || err.Error() != notCarried {
			t.Errorf("without a check: %v, %v", got, err)
		}
	}
	if checker.checks() != 0 {
		t.Errorf("%d checks, want none", checker.checks())
	}
}

// A check that cannot run defers the message, for five minutes. One that does
// not get to its end defers it once, since the message may be the reason: a
// stranger must not cut off peers with it again and again. Then it is rejected
// for good. The log has one line a minute.
func TestFailedChecksDefer(t *testing.T) {
	logged := captureLog(t)
	s := newTransferSite(t)
	missing := controlkeys.Verdict{Result: pgpcontrol.Result{Reason: "no such file", Temporary: true}}
	slow := controlkeys.Verdict{Result: pgpcontrol.Result{Reason: "the program took longer than 3s", Unfinished: true}}
	checker := &gateChecker{}
	s.checkedBy(checker)
	message := s.control("newgroup comp.new")
	try := func(id string, verdict controlkeys.Verdict, want counters.TransferDisposition) {
		t.Helper()
		reason := verdict.Reason
		if want == counters.TransferRejected {
			reason = notCarried
		}
		checker.verdict = verdict
		if got, err := s.fileIn("comp.new", id, message); got != want || err == nil || !strings.Contains(err.Error(), reason) {
			t.Fatalf("%s: %v, %v; want %v for %q", id, got, err, want, reason)
		}
		offer := counters.TransferWanted
		if want == counters.TransferRejected {
			offer = counters.TransferRefused
		}
		if got := s.offer(id); got != offer {
			t.Fatalf("next offer of %s = %v, want %v", id, got, offer)
		}
	}
	const missed, slowly, later = "<missed@example.net>", "<slow@example.net>", "<later@example.net>"
	try(missed, missing, counters.TransferDeferred)
	try(missed, missing, counters.TransferDeferred)
	try(slowly, slow, counters.TransferDeferred)
	try(slowly, slow, counters.TransferRejected)
	if got := logged.count("signatures of control messages cannot be checked at the moment"); got != 1 {
		t.Errorf("%d warnings, want one:\n%s", got, logged.data.String())
	}
	s.now = s.now.Add(5*time.Minute - time.Second)
	try(missed, missing, counters.TransferDeferred)
	try(later, slow, counters.TransferDeferred)
	s.now = s.now.Add(time.Second)
	try(missed, missing, counters.TransferRejected)
	// The program works again: the other one is not lost.
	checker.verdict = s.signedNow()
	if got, err := s.fileIn("comp.new", later, message); got != counters.TransferAccepted {
		t.Fatalf("%v, %v; want accepted", got, err)
	}
}

// When the daemon stops, the messages that wait for their check end at once,
// also behind a program that hangs. They stay on the review list. Those for
// groups that nobody carries come again.
func TestChecksThatWaitEndWithTheDaemon(t *testing.T) {
	stop := make(chan struct{})
	s := newTransferSiteWith(t, t.TempDir(), articles.Options{}, discardDelivery{}, func(options *admission.Options) { options.Stop = stop })
	checker := &gateChecker{verdict: s.signedNow(), running: make(chan string, 2), gate: make(chan struct{})}
	s.checkedBy(checker)
	results := make(chan counters.TransferDisposition, 10)
	send := func(i int) {
		id, command := fmt.Sprintf("<%d@example.net>", i), fmt.Sprintf("newgroup comp.g%d", i)
		got, _ := s.file(id, s.control(command))
		results <- got
	}
	go send(0)
	go send(1)
	<-checker.running
	<-checker.running
	for i := 2; i < 6; i++ {
		go send(i)
	}
	close(stop)
	for i := 6; i < 10; i++ { // Not a free turn, but the stop decides.
		go send(i)
	}
	for range 8 {
		if got := <-results; got != counters.TransferAccepted {
			t.Errorf("a waiting message: %v, want accepted", got)
		}
	}
	if got, err := s.fileIn("comp.new", "<again@example.net>", s.control("newgroup comp.new")); got != counters.TransferDeferred {
		t.Errorf("%v, %v; want deferred", got, err)
	}
	close(checker.gate)
	<-results
	<-results
	if got, err := s.file("<late@example.net>", s.control("newgroup comp.late")); got != counters.TransferAccepted {
		t.Errorf("%v, %v; want accepted", got, err)
	}
	list, err := s.service.ListControls(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(list.Text(), "\tcannot be checked: gonn stopped before the check\n"); got != 9 || list.Count != 9 || checker.checks() != 2 {
		t.Errorf("%d checks, list:\n%s", checker.checks(), list.Text())
	}
}

// Two checks run at a time and eight wait. The next message is deferred and
// not remembered, but one for a carried group is filed and listed as not
// checked. Ordinary articles and unsigned messages do not wait.
func TestTheQueueOfChecksIsBounded(t *testing.T) {
	logged := captureLog(t)
	s := newTransferSite(t)
	const queue = 10
	checker := &gateChecker{verdict: s.signedNow(), running: make(chan string, queue), gate: make(chan struct{})}
	s.checkedBy(checker)
	results := make(chan counters.TransferDisposition, queue)
	send := func(i int) {
		id := fmt.Sprintf("<queued-%d@example.net>", i)
		got, _ := s.fileIn(fmt.Sprintf("comp.g%d", i), id, s.control(fmt.Sprintf("newgroup comp.g%d", i)))
		results <- got
	}
	go send(0)
	go send(1)
	<-checker.running
	<-checker.running
	full := func() bool {
		got, err := s.fileIn("comp.probe", "<probe@example.net>", s.control("newgroup comp.probe"))
		return got == counters.TransferDeferred && errors.Is(err, admission.ErrCheckLater)
	}
	// Of the messages that wait nothing shows but the full queue.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for i := 2; i < queue; i++ {
		go send(i)
	}
	for began := time.Now(); s.service.Counters().ControlChecks.QueueFull == 0; time.Sleep(time.Millisecond) {
		// With ctx at its end, a message that finds a place leaves it at once.
		transfer := admission.Transfer{Peer: "upstream", Identities: []string{"upstream.example"}, PathIdentity: "news.example"}
		raw := transferArticle("comp.probe", "<probe@example.net>", s.control("newgroup comp.probe"))
		if got, err := s.service.File(ctx, transfer, "<probe@example.net>", []byte(raw)); got != counters.TransferDeferred {
			t.Fatalf("%v, %v; want deferred", got, err)
		}
		if time.Since(began) > 10*time.Second {
			t.Fatal("the queue does not get full")
		}
	}
	if !full() || s.offer("<probe@example.net>") != counters.TransferWanted {
		t.Fatal("a message that finds the queue full is not deferred")
	}

	if got, err := s.file("<ordinary@example.net>", s.date("Date", 0)); got != counters.TransferAccepted {
		t.Fatalf("ordinary article: %v, %v", got, err)
	}
	for id, headers := range map[string]string{
		"<carried@example.net>":  s.control("newgroup comp.carried"),
		"<unsigned@example.net>": s.date("Date", 0) + "Control: newgroup comp.unsigned\r\n",
	} {
		if got, err := s.file(id, headers); got != counters.TransferAccepted {
			t.Fatalf("%s: %v, %v", id, got, err)
		}
	}
	list, err := s.service.ListControls(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<carried@example.net>\tnewgroup comp.carried\tcannot be checked: too many control messages wait for the check of their signature\n",
		"<unsigned@example.net>\tnewgroup comp.unsigned\tunsigned\n",
	} {
		if !strings.Contains(list.Text(), want) {
			t.Errorf("the list lacks %q:\n%s", want, list.Text())
		}
	}

	close(checker.gate)
	for range queue {
		if got := <-results; got != counters.TransferAccepted {
			t.Errorf("a queued message: %v, want accepted", got)
		}
	}
	if checker.most != 2 {
		t.Errorf("%d checks at a time, want 2", checker.most)
	}
	if got := s.service.Counters().ControlChecks; got.QueueFull != 3 || got.Applied != queue {
		t.Errorf("counters %+v, want 3 with a full queue and %d applied", got, queue)
	}
	if got := logged.count("signatures of control messages cannot be checked at the moment"); got != 1 {
		t.Errorf("%d warnings, want one:\n%s", got, logged.data.String())
	}
	if got, err := s.fileIn("comp.probe", "<probe@example.net>", s.control("newgroup comp.probe")); got != counters.TransferAccepted {
		t.Errorf("the deferred message again: %v, %v; want accepted", got, err)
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
