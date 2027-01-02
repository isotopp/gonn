package outbound_test

import (
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/peers"
)

// legacyEntry returns the peer with a legacy agreement in place of its login.
func legacyEntry(t testing.TB, peer peers.Peer) peers.Peer {
	t.Helper()
	host, port, err := peers.ParseLegacyAddress(peer.Outbound.Address)
	if err != nil {
		t.Fatal(err)
	}
	peer.Legacy = &peers.Legacy{Outbound: &peers.LegacyOutbound{Host: host, Port: port, Connections: peer.Outbound.Connections}}
	peer.Outbound = nil
	return peer
}

// dialogue plays commands and the replies to them, in turn. An empty command
// or reply is none. A TAKETHIS is followed by its article.
func dialogue(steps ...string) script {
	return func(w *wire) error {
		for i := 0; i < len(steps); i += 2 {
			if steps[i] != "" {
				if err := w.expect(steps[i]); err != nil {
					return err
				}
			}
			if id, found := strings.CutPrefix(steps[i], "TAKETHIS "); found {
				if err := w.expectArticle(sentArticle(id)); err != nil {
					return err
				}
			}
			if steps[i+1] != "" {
				if err := w.send(steps[i+1]); err != nil {
					return err
				}
			}
		}
		return nil
	}
}

// onWire returns the article as gonn sends it.
func onWire(id string) string {
	return strings.ReplaceAll(sentArticle(id), "\r\n.", "\r\n..") + ".\r\n"
}

// A legacy peer gets the feed without TLS and a login, and its offer of
// STARTTLS and AUTHINFO is ignored. The test reads every byte gonn sends.
func TestLegacyFeedSendsNothingButTheFeed(t *testing.T) {
	const id = "<legacy@example.net>"
	const offers = "101 Capabilities\r\nVERSION 2\r\nSTARTTLS\r\nAUTHINFO USER SASL\r\nSASL PLAIN\r\nIHAVE\r\n"
	for _, c := range []struct {
		name    string
		session script
		want    string
	}{
		{"streaming", dialogue("CAPABILITIES", offers+"STREAMING\r\n.", "CHECK "+id, "238 "+id, "TAKETHIS "+id, "239 "+id),
			"CAPABILITIES\r\nCHECK " + id + "\r\nTAKETHIS " + id + "\r\n" + onWire(id)},
		{"IHAVE", func(w *wire) error {
			if err := dialogue("CAPABILITIES", offers+".", "IHAVE "+id, "335 Send it")(w); err != nil {
				return err
			}
			if err := w.expectArticle(sentArticle(id)); err != nil {
				return err
			}
			return w.send("235 Thanks")
		}, "CAPABILITIES\r\nIHAVE " + id + "\r\n" + onWire(id)},
		{"MODE STREAM", dialogue("CAPABILITIES", "500 What?", "MODE STREAM", "203 Go", "CHECK "+id, "438 "+id),
			"CAPABILITIES\r\nMODE STREAM\r\nCHECK " + id + "\r\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t, harnessOptions{legacy: true})
			h.add(id)
			h.peer.play(c.session)
			h.start()
			h.peer.wait(t, "legacy session")
			h.waitQueue()
			h.stop()
			if got := h.peer.transcript(); got != c.want {
				t.Errorf("gonn sent %q; want %q", got, c.want)
			}
		})
	}
}

// A legacy peer that wants a login or TLS gets neither, wherever in the session
// it asks. The log says once what that means, however often gonn tries, and
// once when the peer takes the feed. The article waits meanwhile.
func TestLegacyPeerThatRefusesTheFeed(t *testing.T) {
	const id = "<refused@example.net>"
	const greeting = "200 Hello"
	streams := []string{"", greeting, "CAPABILITIES", "101 Capabilities\r\nSTREAMING\r\n."}
	ihave := []string{"", greeting, "CAPABILITIES", "101 Capabilities\r\n."}
	const login, wantsTLS, address = "the peer wants a login, which a legacy feed never sends", "the peer wants TLS", "takes no feed from the address"
	for _, c := range []struct {
		name    string
		session []string // Commands and replies in turn.
		want    string
	}{
		{"480 as greeting", []string{"", "480 Login"}, login},
		{"483 as greeting", []string{"", "483 TLS"}, wantsTLS},
		{"502 as greeting", []string{"", "502 You have no permission to talk"}, address},
		{"480 to CAPABILITIES", []string{"", greeting, "CAPABILITIES", "480 Login"}, login},
		{"480 to MODE STREAM", []string{"", greeting, "CAPABILITIES", "500 What?", "MODE STREAM", "480 Login"}, login},
		{"483 to MODE STREAM", []string{"", greeting, "CAPABILITIES", "500 What?", "MODE STREAM", "483 TLS"}, wantsTLS},
		{"480 to CHECK", append(streams[:4:4], "CHECK "+id, "480 Login"), login},
		{"483 to CHECK", append(streams[:4:4], "CHECK "+id, "483 TLS"), wantsTLS},
		{"480 to TAKETHIS", append(streams[:4:4], "CHECK "+id, "238 "+id, "TAKETHIS "+id, "480 Login"), login},
		{"480 to IHAVE", append(ihave[:4:4], "IHAVE "+id, "480 Login"), login},
		{"502 to IHAVE", append(ihave[:4:4], "IHAVE "+id, "502 Transfer permission denied"), address},
	} {
		t.Run(c.name, func(t *testing.T) {
			var log logBuffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })

			h := newHarness(t, harnessOptions{legacy: true})
			h.peer.silent = true
			h.add(id)
			const refusals = 3
			var sent strings.Builder
			for range refusals {
				h.peer.play(dialogue(c.session...))
				for i := 0; i < len(c.session); i += 2 {
					if command := c.session[i]; command != "" {
						sent.WriteString(command + "\r\n")
						if strings.HasPrefix(command, "TAKETHIS ") {
							sent.WriteString(onWire(id))
						}
					}
				}
			}
			h.start()
			for n := int32(1); n <= refusals; n++ {
				h.redial(n)
				h.peer.wait(t, fmt.Sprintf("session %d", n))
				h.peer.waitEnded(t, n)
			}
			h.waitQueue(id)

			h.peer.play(dialogue(append(ihave[:4:4], "IHAVE "+id, "435 Duplicate")...))
			sent.WriteString("CAPABILITIES\r\nIHAVE " + id + "\r\n")
			h.redial(refusals + 1)
			h.peer.wait(t, "the session that works")
			h.waitQueue()
			h.waitFor("recovery in the log", func() bool { return strings.Contains(log.String(), "restored") })
			h.stop()

			text := log.String()
			failed := strings.Count(text, "outbound connection failed")
			if restored := strings.Count(text, "outbound connection restored"); failed != 1 || restored != 1 || !strings.Contains(text, c.want) {
				t.Errorf("logged %d failures and %d restored; want one of each, with %q:\n%s", failed, restored, c.want, text)
			}
			if got := h.peer.transcript(); got != sent.String() || strings.Contains(strings.ToUpper(got), "AUTHINFO") {
				t.Errorf("gonn sent %q; want %q", got, sent.String())
			}
		})
	}
}

// The refusal is no fault of the articles that were on offer, so they do not
// have to go one at a time afterwards.
func TestLegacyRefusalDoesNotSlowTheQueue(t *testing.T) {
	t.Parallel()
	h := newHarness(t, harnessOptions{legacy: true})
	ids := []string{"<a@example.net>", "<b@example.net>", "<c@example.net>"}
	for _, id := range ids {
		h.add(id)
	}
	checks := []string{"CHECK " + ids[0], "", "CHECK " + ids[1], "", "CHECK " + ids[2]}
	h.peer.play(
		dialogue(append([]string{"CAPABILITIES", "101 Capabilities\r\nSTREAMING\r\n."}, append(checks, "480 Login")...)...),
		dialogue(append([]string{"CAPABILITIES", "101 Capabilities\r\nSTREAMING\r\n."},
			append(checks, "438 "+ids[0]+"\r\n438 "+ids[1]+"\r\n438 "+ids[2])...)...))
	h.start()
	h.peer.wait(t, "refused session")
	h.redial(2)
	h.peer.wait(t, "second session")
	h.waitQueue()
}

// A legacy peer has the agreed number of connections, pause, purge and counters
// like any other.
func TestLegacyFeedOnSeveralConnections(t *testing.T) {
	bothModes(t, func(t *testing.T, streams bool) {
		h := newHarness(t, harnessOptions{legacy: true, connections: 2})
		ids := h.addMany(200)
		m := newMarket(streams)
		m.serve(h, 10)
		h.start()
		m.waitSessions(t, 2)
		h.waitOpen(2)
		m.release()
		h.waitQueue()
		m.wantOnce(t, ids, 2)
		h.wantCounts(200, 0, 0)

		h.publish(func(p *peers.Peer) { p.OutboundPaused = true })
		h.waitOpen(0)
		h.add("<paused@example.net>")
		h.settle()
		h.wantWaiting(1)
		if n, err := h.service.Purge(fakePeer); n != 1 || err != nil {
			t.Errorf("Purge = %d, %v; want 1", n, err)
		}
		h.wantWaiting(0)
		if got := h.peer.sessions.Load(); got != 2 {
			t.Errorf("%d sessions; want 2", got)
		}
	})
}

// A reload that turns the login into a legacy agreement ends the connection
// with the login, and the next one has none.
func TestChangeToALegacyAgreementEndsTheLogin(t *testing.T) {
	t.Parallel()
	h := newHarness(t, harnessOptions{})
	const first, second = "<first@example.net>", "<second@example.net>"
	h.add(first)
	h.peer.play(func(w *wire) error {
		return dialogue("CAPABILITIES", "101 Capabilities\r\nSTREAMING\r\n.", "CHECK "+first, "438 "+first)(w)
	})
	h.start()
	h.peer.wait(t, "session with a login")
	h.waitQueue()

	legacy := newDownstream(t, t.TempDir(), true)
	t.Cleanup(func() { _ = legacy.listener.Close(); h.stop(); legacy.handlers.Wait() })
	legacy.play(dialogue("CAPABILITIES", "101 Capabilities\r\nSTREAMING\r\n.", "CHECK "+second, "438 "+second))
	h.publish(func(p *peers.Peer) {
		p.Outbound.Address = legacy.listener.Addr().String()
		*p = legacyEntry(t, *p)
	})
	h.peer.waitEnded(t, 1)
	h.add(second)
	h.waitQueue()
	legacy.wait(t, "legacy session")
	if got, want := legacy.transcript(), "CAPABILITIES\r\nCHECK "+second+"\r\n"; got != want {
		t.Errorf("gonn sent %q; want %q", got, want)
	}
	if got := h.peer.sessions.Load(); got != 1 {
		t.Errorf("%d sessions with a login; want 1", got)
	}
}
