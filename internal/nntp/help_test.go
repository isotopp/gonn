package nntp_test

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"gonn/internal/nntp"
)

// sessionState is how far a test session has come: before TLS, encrypted
// but not logged in, or logged in.
type sessionState int

const (
	plainState sessionState = iota
	encryptedState
	loggedInState
)

var sessionStates = map[sessionState]string{plainState: "before TLS", encryptedState: "before login", loggedInState: "after login"}

// session starts a session of the site's service in the state.
func (s *testSite) session(role nntp.Role, state sessionState) *client {
	s.t.Helper()
	switch state {
	case plainState:
		return s.dial(false)
	case encryptedState:
		return s.dial(true)
	}
	if role == nntp.ReaderRole {
		return s.reader()
	}
	return s.feed()
}

// help sends HELP and returns the command words its lines start with.
func (c *client) help() []string {
	c.t.Helper()
	lines := c.doBlock("HELP", "100 Help text follows")
	var words []string
	for _, line := range lines {
		if !utf8.ValidString(line) {
			c.t.Fatalf("HELP line %q is not UTF-8", line)
		}
		word, _, _ := strings.Cut(strings.TrimSpace(line), " ")
		if word != strings.ToUpper(word) || word == "" {
			c.t.Fatalf("HELP line %q does not start with a command", line)
		}
		if !slices.Contains(words, word) {
			words = append(words, word)
		}
	}
	return words
}

// HELP of RFC 3977 §7.2 answers 100 with the commands the service accepts
// in the session's state, before and after login.
func TestHELPInEachState(t *testing.T) {
	always := []string{"CAPABILITIES", "HELP", "QUIT"}
	// STARTTLS answers 502 once TLS is active, AUTHINFO after login.
	plain := append(slices.Clone(always), "STARTTLS")
	encrypted := append(slices.Clone(always), "AUTHINFO")
	for _, test := range []struct {
		role nntp.Role
		want map[sessionState][]string
	}{
		{nntp.TransitRole, map[sessionState][]string{
			plainState: plain, encryptedState: encrypted,
			loggedInState: append(slices.Clone(always), "CHECK", "HEAD", "IHAVE", "MODE", "STAT", "TAKETHIS"),
		}},
		{nntp.ReaderRole, map[sessionState][]string{
			plainState: plain, encryptedState: append(slices.Clone(encrypted), "MODE"),
			loggedInState: append(slices.Clone(always), "MODE",
				"ARTICLE", "BODY", "DATE", "GROUP", "HDR", "HEAD", "LAST", "LIST", "LISTGROUP", "NEWGROUPS", "NEWNEWS", "NEXT", "OVER", "POST", "STAT", "XHDR", "XOVER"),
		}},
	} {
		for state, name := range sessionStates {
			t.Run(string(test.role)+" "+name, func(t *testing.T) {
				c := newTestSite(t, test.role, siteOptions{}).session(test.role, state)
				got, want := c.help(), slices.Clone(test.want[state])
				slices.Sort(got)
				slices.Sort(want)
				if !slices.Equal(got, want) {
					t.Fatalf("HELP lists %q, want %q", got, want)
				}
				c.do("help", 100)
				c.block()
				if state != plainState {
					c.do("HELP me", 501)
				}
			})
		}
	}
}

// probeWords are the commands of RFC 3977 Appendix B and its extensions
// (RFC 4642, 4643, 4644, 6048) and common ones of other servers. The
// probe adds the commands of gonn's own table.
var probeWords = []string{
	"ARTICLE", "AUTHINFO", "BODY", "CAPABILITIES", "CHECK", "COMPRESS", "DATE", "GROUP", "HDR", "HEAD", "HELP",
	"IHAVE", "LAST", "LIST", "LISTGROUP", "MODE", "NEWGROUPS", "NEWNEWS", "NEXT", "OVER", "POST", "QUIT",
	"SLAVE", "STARTTLS", "STAT", "TAKETHIS", "XGTITLE", "XHDR", "XOVER", "XPAT", "XROVER",
}

// multiLine are the replies followed by a block when the command is sent
// without arguments.
var multiLine = []int{100, 101, 215, 220, 221, 222, 224, 225}

// probe sends each command once in a session of the state, mostly bare,
// and returns its reply code. Commands that end the session or wait for an
// article each get a session of their own.
func (s *testSite) probe(role nntp.Role, state sessionState) map[string]int {
	s.t.Helper()
	words := slices.Clone(probeWords)
	for _, word := range nntp.CommandWords(role) {
		if !slices.Contains(words, word) {
			words = append(words, word)
		}
	}
	codes := map[string]int{}
	shared := s.session(role, state)
	for _, word := range words {
		line := word
		if word == "MODE" {
			line = map[nntp.Role]string{nntp.TransitRole: "MODE STREAM", nntp.ReaderRole: "MODE READER"}[role]
		}
		switch word {
		case "QUIT", "STARTTLS", "POST":
			c := s.session(role, state)
			c.write(line + "\r\n")
			codes[word] = code(c)
			_ = c.raw.Close()
		case "TAKETHIS": // An article follows, so the session reads one.
			c := s.session(role, state)
			wait := c.writeAsync(line + "\r\n.\r\n")
			codes[word] = code(c)
			_ = c.raw.Close()
			_ = wait()
		default:
			shared.write(line + "\r\n")
			codes[word] = code(shared)
			if slices.Contains(multiLine, codes[word]) {
				shared.block()
			}
		}
	}
	return codes
}

func code(c *client) int {
	c.t.Helper()
	line := c.line()
	value, err := strconv.Atoi(line[:min(3, len(line))])
	if err != nil {
		c.t.Fatalf("reply %q has no code", line)
	}
	return value
}

// refused reports whether a reply refuses a command without running it:
// 500 for a command the service does not offer (RFC 3977 §3.2.1), 483
// before TLS (RFC 4642), 480 before login (RFC 4643), and 502 for STARTTLS
// and AUTHINFO once they are done.
func refused(code int) bool { return code == 500 || code == 483 || code == 480 || code == 502 }

// HELP lists exactly the commands the service runs in each state: every
// command that is not refused, and none that is (RFC 3977 §7.2). No
// mandatory command (RFC 3977 §3.4 and Appendix B) answers 500 on any
// service in any state (§3.2.1).
func TestHELPListsTheCommandsTheServiceRuns(t *testing.T) {
	mandatory := []string{"CAPABILITIES", "HEAD", "HELP", "QUIT", "STAT"}
	for _, role := range []nntp.Role{nntp.TransitRole, nntp.ReaderRole} {
		for state, name := range sessionStates {
			t.Run(string(role)+" "+name, func(t *testing.T) {
				site := newTestSite(t, role, siteOptions{})
				listed := site.session(role, state).help()
				codes := site.probe(role, state)
				for _, word := range slices.Sorted(maps.Keys(codes)) {
					if runs := !refused(codes[word]); runs != slices.Contains(listed, word) {
						t.Errorf("%s answers %d, HELP lists %q", word, codes[word], listed)
					}
				}
				for _, word := range mandatory {
					if codes[word] == 500 {
						t.Errorf("mandatory %s answers 500", word)
					}
				}
			})
		}
	}
}
