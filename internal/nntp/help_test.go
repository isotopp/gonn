package nntp_test

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/nntp"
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

// mode is the mode of a test session: transit, which every session starts
// in, or reader, after MODE READER.
type mode string

const (
	transitMode mode = "transit"
	readerMode  mode = "reader"
)

var modes = []mode{transitMode, readerMode}

// session starts a session in the mode and the state. One in reader mode
// sends MODE READER first.
func (s *testSite) session(m mode, state sessionState) *client {
	s.t.Helper()
	switch {
	case state == loggedInState && m == readerMode:
		return s.reader()
	case state == loggedInState:
		return s.feed()
	case m == readerMode:
		return s.switched(state == encryptedState)
	}
	return s.dial(state == encryptedState)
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
		word, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		if word != strings.ToUpper(word) || word == "" {
			c.t.Fatalf("HELP line %q does not start with a command", line)
		}
		if word == "MODE" { // MODE READER and MODE STREAM are told apart.
			variant, _, _ := strings.Cut(rest, " ")
			word += " " + variant
		}
		if !slices.Contains(words, word) {
			words = append(words, word)
		}
	}
	return words
}

// HELP of RFC 3977 §7.2 answers 100 with the commands the session accepts
// in its mode and state, before and after login. MODE READER is listed
// wherever it works: before login in transit mode, and in reader mode.
func TestHELPInEachState(t *testing.T) {
	always := []string{"CAPABILITIES", "HELP", "QUIT"}
	// STARTTLS answers 502 once TLS is active, AUTHINFO after login.
	plain := append(slices.Clone(always), "STARTTLS", "MODE READER")
	encrypted := append(slices.Clone(always), "AUTHINFO", "MODE READER")
	for _, test := range []struct {
		mode mode
		want map[sessionState][]string
	}{
		{transitMode, map[sessionState][]string{
			plainState: plain, encryptedState: encrypted,
			loggedInState: append(slices.Clone(always), "CHECK", "HEAD", "IHAVE", "MODE STREAM", "STAT", "TAKETHIS"),
		}},
		{readerMode, map[sessionState][]string{
			plainState: plain, encryptedState: encrypted,
			loggedInState: append(slices.Clone(always), "MODE READER",
				"ARTICLE", "BODY", "DATE", "GROUP", "HDR", "HEAD", "LAST", "LIST", "LISTGROUP", "NEWGROUPS", "NEWNEWS", "NEXT", "OVER", "POST", "STAT", "XHDR", "XOVER", "XPAT"),
		}},
	} {
		for state, name := range sessionStates {
			t.Run(string(test.mode)+" "+name, func(t *testing.T) {
				c := newTestSite(t, siteOptions{}).session(test.mode, state)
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
	"IHAVE", "LAST", "LIST", "LISTGROUP", "MODE READER", "MODE STREAM", "NEWGROUPS", "NEWNEWS", "NEXT", "OVER", "POST", "QUIT",
	"SLAVE", "STARTTLS", "STAT", "TAKETHIS", "XGTITLE", "XHDR", "XOVER", "XPAT", "XROVER",
}

// multiLine are the replies followed by a block when the command is sent
// without arguments.
var multiLine = []int{100, 101, 215, 220, 221, 222, 224, 225}

// probe sends each command once in a session of the mode and state, mostly
// bare, and returns its reply code. Commands that end the session, change
// its mode or wait for an article each get a session of their own. MODE
// is probed as MODE READER and MODE STREAM; reader mode takes only MODE
// READER.
func (s *testSite) probe(m mode, state sessionState) map[string]int {
	s.t.Helper()
	words := slices.Clone(probeWords)
	if m == readerMode {
		words = slices.DeleteFunc(words, func(word string) bool { return word == "MODE STREAM" })
	}
	for _, word := range nntp.CommandWords(m == readerMode) {
		if !slices.Contains(words, word) && word != "MODE" {
			words = append(words, word)
		}
	}
	codes := map[string]int{}
	shared := s.session(m, state)
	for _, word := range words {
		line := word
		switch word {
		case "QUIT", "STARTTLS", "POST", "MODE READER":
			c := s.session(m, state)
			c.write(line + "\r\n")
			codes[word] = code(c)
			_ = c.raw.Close()
		case "TAKETHIS": // An article follows, so the session reads one.
			c := s.session(m, state)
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

// HELP lists exactly the commands the service runs in each mode and
// state: every command that is not refused, and none that is (RFC 3977
// §7.2). No mandatory command (RFC 3977 §3.4 and Appendix B) answers 500 in
// any mode or state (§3.2.1). TestTransitRefusesMODEREADER checks that
// HELP does not list MODE READER while reader mode is off.
func TestHELPListsTheCommandsTheServiceRuns(t *testing.T) {
	mandatory := []string{"CAPABILITIES", "HEAD", "HELP", "QUIT", "STAT"}
	for _, m := range modes {
		for state, name := range sessionStates {
			t.Run(string(m)+" "+name, func(t *testing.T) {
				site := newTestSite(t, siteOptions{})
				listed := site.session(m, state).help()
				codes := site.probe(m, state)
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
