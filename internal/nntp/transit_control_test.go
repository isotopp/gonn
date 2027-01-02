package nntp_test

import (
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/controlkeys"
	"github.com/isotopp/gonn/internal/pgpcontrol"
)

// controlGate checks control messages for a test: one with "genuine" in its body is
// genuine, and one with "short key" cannot be checked.
type controlGate struct{}

func (controlGate) Check(article []byte, _ controlkeys.Names) controlkeys.Verdict {
	text := string(article)
	switch {
	case strings.Contains(text, "genuine"):
		return controlkeys.Verdict{Result: pgpcontrol.Result{Outcome: pgpcontrol.Good, SignedAt: time.Now()},
			Key: controlkeys.Key{Enabled: true}, Covers: true}
	case strings.Contains(text, "short key"):
		return controlkeys.Verdict{Result: pgpcontrol.Result{Reason: "the key has only 512 bits"}}
	}
	return controlkeys.Verdict{Result: pgpcontrol.Result{Outcome: pgpcontrol.Bad, Reason: "forged"}}
}

func (controlGate) Again(verdict controlkeys.Verdict, _ controlkeys.Names) controlkeys.Verdict {
	return verdict
}

func (controlGate) CanCover(controlkeys.Names) bool { return true }

// checked has the site check control messages.
func (s *testSite) checked() {
	s.admission.PublishControlChecks(admission.ControlChecks{Checker: controlGate{}})
}

// signedNewgroup is a newgroup that names only its own group, with a signature
// for controlGate to judge by the body.
func signedNewgroup(id, group, body string) string {
	return strings.Replace(feedArticle(id, group, body+"\r\n"), "Subject: ",
		"Control: newgroup "+group+"\r\nX-PGP-Sig: 1 Control AAAA =AAAA\r\nSubject: ", 1)
}

func take(id, raw string) string { return "TAKETHIS " + id + "\r\n" + wire(raw) }

// A genuine message for a group that nobody carries is accepted. A forged one
// gets the answer of any article without a carried group, and so does one that
// cannot be checked.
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
	ihave("<s1@example.net>", "comp.s1", "short key", 437)

	wait := c.writeAsync(take("<g2@example.net>", signedNewgroup("<g2@example.net>", "comp.g2", "genuine")) +
		take("<f2@example.net>", signedNewgroup("<f2@example.net>", "comp.f2", "forged")) +
		take("<s2@example.net>", signedNewgroup("<s2@example.net>", "comp.s2", "short key")))
	c.expectLine("239 <g2@example.net>")
	c.expectLine("439 <f2@example.net>")
	c.expectLine("439 <s2@example.net>")
	if err := wait(); err != nil {
		t.Fatal(err)
	}
	c.do("CHECK <f2@example.net>", 438)
	if s.stored("<f1@example.net>") || s.stored("<f2@example.net>") || !s.stored("<g1@example.net>") {
		t.Error("want the genuine messages stored and no other")
	}
	if got := len(s.delivery.list()); got != 2 {
		t.Errorf("%d queued for peers, want 2", got)
	}
}

// A reader cannot post a control message for a group, signed or not, carried or
// not.
func TestReadersPostNoGroupControls(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	s.checked()
	c := s.dial(true)
	c.do("MODE READER", 201)
	c.login(readerUser, readerSecret, 281)
	for _, group := range []string{"comp.new", carriedGroup} {
		c.do("POST", 340)
		c.write(wire(signedNewgroup("<posted@example.net>", group, "genuine")))
		c.expect(441)
	}
	if s.filed("<posted@example.net>") {
		t.Error("the post is filed")
	}
}
