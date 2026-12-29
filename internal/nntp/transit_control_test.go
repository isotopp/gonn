package nntp_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"gonn/internal/admission"
	"gonn/internal/controlkeys"
	"gonn/internal/pgpcontrol"
)

// controlGate checks control messages for a test. A check of a message with
// "hold" in its body says on held that it runs, and ends when release is
// closed. One with "genuine" is genuine, and one with "slow" could not be
// checked.
type controlGate struct {
	held    chan struct{}
	release chan struct{}

	mu             sync.Mutex
	now, most, all int
}

func (g *controlGate) Check(_ context.Context, article []byte, _ controlkeys.Names) controlkeys.Verdict {
	g.mu.Lock()
	g.all++
	g.now++
	g.most = max(g.most, g.now)
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		g.now--
		g.mu.Unlock()
	}()
	text := string(article)
	if strings.Contains(text, "hold") {
		g.held <- struct{}{}
		<-g.release
	}
	switch {
	case strings.Contains(text, "genuine"):
		return controlkeys.Verdict{Result: pgpcontrol.Result{Outcome: pgpcontrol.Good, SignedAt: time.Now()},
			Key: controlkeys.Key{Enabled: true}, Covers: true}
	case strings.Contains(text, "slow"):
		return controlkeys.Verdict{Result: pgpcontrol.Result{Reason: "the program took longer than 3s", Temporary: true}}
	}
	return controlkeys.Verdict{Result: pgpcontrol.Result{Outcome: pgpcontrol.Bad, Reason: "forged"}}
}

func (g *controlGate) Again(verdict controlkeys.Verdict, _ controlkeys.Names) controlkeys.Verdict {
	return verdict
}

func (g *controlGate) Look([]byte) (controlkeys.Verdict, bool) { return controlkeys.Verdict{}, false }

func (g *controlGate) CanCover(controlkeys.Names) bool { return true }

// checked has the site check control messages.
func (s *testSite) checked() *controlGate {
	gate := &controlGate{held: make(chan struct{}, 100), release: make(chan struct{})}
	s.admission.PublishControlChecks(admission.ControlChecks{Checker: gate, GnuPG: "1.4.23"})
	return gate
}

// signedNewgroup is a newgroup that names only its own group, with a signature
// for controlGate to judge by the body.
func signedNewgroup(id, group, body string) string {
	return strings.Replace(feedArticle(id, group, body+"\r\n"), "Subject: ",
		"Control: newgroup "+group+"\r\nX-PGP-Sig: 1 Control AAAA =AAAA\r\nSubject: ", 1)
}

func take(id, raw string) string { return "TAKETHIS " + id + "\r\n" + wire(raw) }

// A genuine message for a group that nobody carries is accepted. A forged one
// gets the answer of any article without a carried group. One that cannot be
// checked now is put off with 436, or with 400 and the end of the connection to
// TAKETHIS (RFC 4644 section 2.5.1), where 439 would lose it, and is wanted
// again.
func TestRepliesToMessagesForUncarriedGroups(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	s.checked()
	c := s.feed()
	ihave := func(id, group, body string, code int) string {
		t.Helper()
		c.do("IHAVE "+id, 335)
		c.write(wire(signedNewgroup(id, group, body)))
		return c.expect(code)
	}
	ihave("<g1@example.net>", "comp.g1", "genuine", 235)
	if got := ihave("<f1@example.net>", "comp.f1", "forged", 437); got != "437 Article rejected: article has no carried newsgroup" {
		t.Errorf("forged: %q", got)
	}
	c.do("IHAVE <f1@example.net>", 435)
	ihave("<s1@example.net>", "comp.s1", "slow", 436)
	c.do("CHECK <s1@example.net>", 238)
	ihave("<s1@example.net>", "comp.s1", "genuine", 235)

	wait := c.writeAsync(take("<g2@example.net>", signedNewgroup("<g2@example.net>", "comp.g2", "genuine")) +
		take("<f2@example.net>", signedNewgroup("<f2@example.net>", "comp.f2", "forged")) +
		take("<s2@example.net>", signedNewgroup("<s2@example.net>", "comp.s2", "slow")))
	c.expectLine("239 <g2@example.net>")
	c.expectLine("439 <f2@example.net>")
	c.expectLine("400 Article transfer temporarily unavailable")
	c.expectClosed()
	_ = wait()
	c = s.feed()
	c.do("CHECK <f2@example.net>", 438)
	c.do("CHECK <s2@example.net>", 238)
	if s.stored("<f1@example.net>") || s.stored("<f2@example.net>") || !s.stored("<g1@example.net>") {
		t.Error("want the genuine messages stored and no other")
	}
	if got := len(s.delivery.list()); got != 3 {
		t.Errorf("%d queued for peers, want 3", got)
	}
}

// While messages wait for their check, other sessions go on, however many
// messages one session sends: it has one check at a time, and none holds an
// ingest worker, of which the site has four. The later articles of the same
// session are filed too, and their replies wait for those before them.
func TestChecksHoldUpNobodyElse(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	gate := s.checked()
	flooding := s.feed()
	const messages = 20
	var stream strings.Builder
	for i := range messages {
		id, group := fmt.Sprintf("<hold-%d@example.net>", i), fmt.Sprintf("comp.g%d", i)
		if i == messages-1 {
			group = carriedGroup // It is checked once it is filed.
		}
		stream.WriteString(take(id, strings.Replace(signedNewgroup(id, group, "hold"), "newgroup "+carriedGroup, "newgroup comp.carried", 1)))
	}
	const after = "<after@example.net>"
	stream.WriteString(take(after, feedArticle(after, carriedGroup, "after\r\n")))
	wait := flooding.writeAsync(stream.String())
	<-gate.held
	other := s.feed()
	for i := range 8 {
		id := fmt.Sprintf("<other-%d@example.net>", i)
		other.write(take(id, feedArticle(id, carriedGroup, "other\r\n")))
		other.expectLine("239 " + id)
	}
	if err := wait(); err != nil {
		t.Fatal(err)
	}
	for began := time.Now(); !s.stored(after); time.Sleep(time.Millisecond) {
		if time.Since(began) > closeWait {
			t.Fatal("the article after the messages is not filed")
		}
	}
	close(gate.release)
	for i := range messages {
		want := 439
		if i == messages-1 {
			want = 239
		}
		flooding.expectLine(fmt.Sprintf("%d <hold-%d@example.net>", want, i))
	}
	flooding.expectLine("239 " + after)
	if gate.most != 1 || gate.all != messages {
		t.Errorf("%d checks, %d at a time; want %d, one at a time", gate.all, gate.most, messages)
	}
}

// Many sessions with made-up signatures get no more than two checks at a time
// between them, and the articles of an ordinary session keep flowing.
func TestFloodOfForgedMessages(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	gate := s.checked()
	const sessions, messages = 14, 25
	flood := make([]*client, sessions)
	for i := range flood {
		flood[i] = s.feed()
	}
	ordinary := s.feed()
	var senders sync.WaitGroup
	for n, c := range flood {
		senders.Go(func() {
			for i := range messages {
				id := fmt.Sprintf("<flood-%d-%d@example.net>", n, i)
				fmt.Fprintf(c.conn, "IHAVE %s\r\n", id)
				if line, err := c.r.ReadString('\n'); err != nil || !strings.HasPrefix(line, "335 ") {
					t.Errorf("offer: %q, %v", line, err)
					return
				}
				fmt.Fprint(c.conn, wire(signedNewgroup(id, "comp.flood", "forged")))
				if line, err := c.r.ReadString('\n'); err != nil || !strings.HasPrefix(line, "437 ") && !strings.HasPrefix(line, "436 ") {
					t.Errorf("transfer: %q, %v", line, err)
					return
				}
			}
		})
	}
	for i := range 50 {
		id := fmt.Sprintf("<ordinary-%d@example.net>", i)
		ordinary.write(take(id, feedArticle(id, carriedGroup, "ordinary\r\n")))
		ordinary.expectLine("239 " + id)
	}
	senders.Wait()
	got := s.admission.Counters()
	if gate.most > 2 {
		t.Errorf("%d checks at a time", gate.most)
	}
	if got.Accepted != 50 || got.Rejected+got.Deferred != sessions*messages || got.Deferred != got.ControlChecks.QueueFull || int64(gate.all) != got.Rejected {
		t.Errorf("accepted %d, rejected %d, deferred %d, queue full %d, checks %d", got.Accepted, got.Rejected, got.Deferred,
			got.ControlChecks.QueueFull, gate.all)
	}
}

// A reader cannot post a control message for a group, signed or not, carried or
// not, and nothing is checked for one.
func TestReadersPostNoGroupControls(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	gate := s.checked()
	c := s.dial(true)
	c.do("MODE READER", 201)
	c.login(readerUser, readerSecret, 281)
	for _, group := range []string{"comp.new", carriedGroup} {
		c.do("POST", 340)
		c.write(wire(signedNewgroup("<posted@example.net>", group, "genuine")))
		c.expect(441)
	}
	if gate.all != 0 || s.filed("<posted@example.net>") {
		t.Errorf("%d checks, filed %v", gate.all, s.filed("<posted@example.net>"))
	}
}
