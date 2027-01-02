package nntp_test

import (
	"context"
	"crypto/tls"
	"fmt"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/searchlimit"
)

// shortRange is how many articles a command may read without waiting for others.
const shortRange = 1000

// longSite holds two articles more than that in the carried group.
func longSite(t *testing.T) *testSite {
	s := newTestSite(t, siteOptions{})
	for i := 1; i <= shortRange+2; i++ {
		s.file(longID(i), carriedGroup, "x\r\n")
	}
	return s
}

func longID(i int) string { return fmt.Sprintf("<%d@example.net>", i) }

// longCommands are those that read more articles than that at once, with the
// reply, and shortCommands the same for as many as an ordinary newsreader gets of
// a group at first.
var (
	longCommands = map[string]string{
		"OVER 1-":                               "224 Overview information follows",
		"XOVER 1-1001":                          "224 Overview information follows",
		"HDR Subject 2-":                        "225 Headers follow",
		"XHDR Subject 1-":                       "221 Headers follow",
		"NEWNEWS * 19700101 000000 GMT":         newnewsReply,
		"LISTGROUP":                             longGroup,
		"LISTGROUP " + carriedGroup + " 1-1001": longGroup,
	}
	shortCommands = map[string]string{
		"OVER 1-1000":                            "224 Overview information follows",
		"XOVER 3-":                               "224 Overview information follows",
		"HDR Subject 1-1000":                     "225 Headers follow",
		"XHDR Subject 3-":                        "221 Headers follow",
		"HDR Subject 3-90000":                    "225 Headers follow",
		"LISTGROUP " + carriedGroup + " 1-1000":  longGroup,
		"LISTGROUP " + carriedGroup + " 3-90000": longGroup,
	}
)

// longGroup is the reply to LISTGROUP for the carried group of longSite.
const longGroup = "211 1002 1 1002 " + carriedGroup

const tooMany = "403 Too many large requests at once; try again later"

// A command over more than 1,000 articles takes turns with the other searches of
// its account, as XPAT does. One that has to wait too long gets 403, and the session
// goes on. Commands over fewer never wait.
func TestLongRangesWaitForTheirTurn(t *testing.T) {
	s := longSite(t)
	open := func() *client {
		c := s.reader()
		c.do("GROUP "+carriedGroup, 211)
		return c
	}
	// The connections buffer nothing, so this search lasts until its result is
	// read.
	first, c := open(), open()
	first.write("XPAT Subject 1- *7*\r\n")
	first.expectLine(xpatFollows)
	s.service.SetSearchWait(time.Millisecond)
	for command, reply := range shortCommands {
		if lines := c.doBlock(command, reply); len(lines) != shortRange {
			t.Errorf("%s gives %d lines", command, len(lines))
		}
	}
	for command := range longCommands {
		c.exchange(command, tooMany)
	}
	// A LISTGROUP that gets no turn does not change the current group.
	c.do("GROUP "+emptyGroup, 211)
	c.exchange("LISTGROUP "+carriedGroup, tooMany)
	expectLines(t, c.doBlock("LISTGROUP", "211 0 1 0 "+emptyGroup))
	c.do("GROUP "+carriedGroup, 211)

	// A client that has gone looks like one that only ends its side, so its command
	// waits as long as others, and no longer.
	s.service.SetSearchWait(100 * time.Millisecond)
	gone := open()
	gone.write("OVER 1-\r\n")
	s.waitForSearches(2)
	_ = gone.raw.Close()
	s.waitForSearches(1)
	s.service.SetSearchWait(sessionWait)

	c.write("OVER 1-\r\n")
	s.waitForSearches(2)
	first.block()
	c.expectLine("224 Overview information follows")
	if lines := c.block(); len(lines) != shortRange+2 {
		t.Errorf("OVER gives %d lines after its wait", len(lines))
	}
	s.waitForSearches(0)
}

// A long command gives all lines, in order, and a command that the client has sent
// ahead is answered next.
func TestLongRangesGiveAllLinesInOrder(t *testing.T) {
	s := longSite(t)
	c := s.reader()
	c.do("GROUP "+carriedGroup, 211)
	for command, line := range map[string]func(i int) string{
		"HDR Message-ID 1-":             func(i int) string { return fmt.Sprintf("%d %s", i, longID(i)) },
		"XHDR Message-ID 1-":            func(i int) string { return fmt.Sprintf("%d %s", i, longID(i)) },
		"NEWNEWS * 19700101 000000 GMT": func(i int) string { return longID(shortRange + 3 - i) },
		"LISTGROUP " + carriedGroup:     func(i int) string { return fmt.Sprint(i) },
	} {
		wait := c.writeAsync(command + "\r\nSTAT 1\r\n")
		c.line()
		lines := c.block()
		c.expect(223)
		if err := wait(); err != nil {
			t.Fatal(err)
		}
		if len(lines) != shortRange+2 {
			t.Fatalf("%s gives %d lines", command, len(lines))
		}
		for i, got := range lines {
			if got != line(i+1) {
				t.Fatalf("%s: line %d is %q, want %q", command, i+1, got, line(i+1))
			}
		}
	}
	// No article has the field, but the range has articles.
	expectLines(t, c.doBlock("XHDR X-None 1-", "221 Headers follow"))
	c.exchange("OVER 5000-90000", "423 No articles in that range")
}

// While a client takes its lines, others have the turn: the other sessions of the
// same account too, so that a newsreader can load several groups at once. And the
// searches of others, with XPAT or on the web, do not keep it waiting.
func TestLongRangesOfSlowClientsKeepNobodyWaiting(t *testing.T) {
	s := longSite(t)
	limit := s.service.SearchLimit()
	limit.SetWait(sessionWait / 6)
	for i := range searchlimit.MaxSearches {
		for _, from := range []searchlimit.Interface{searchlimit.XPAT, searchlimit.Web} {
			search, err := limit.Begin(context.Background(), from, fmt.Sprint(from, "other", i))
			if err != nil {
				t.Fatal(err)
			}
			defer search.End()
		}
	}
	c := s.reader()
	c.do("GROUP "+carriedGroup, 211)
	for command, reply := range longCommands {
		var slow []*client
		for range searchlimit.MaxRanges + 1 {
			one := s.reader()
			one.do("GROUP "+carriedGroup, 211)
			one.write(command + "\r\n")
			one.expectLine(reply)
			slow = append(slow, one)
		}
		if lines := c.doBlock("OVER 1-", "224 Overview information follows"); len(lines) != shortRange+2 {
			t.Errorf("%d lines beside %s", len(lines), command)
		}
		for _, one := range slow {
			_ = one.raw.Close()
		}
		s.waitForSearches(2 * searchlimit.MaxSearches)
	}
}

// A script can send all its commands, end its side of the connection and then read.
func TestLongRangesForAClientThatOnlyReads(t *testing.T) {
	s := longSite(t)
	for command, reply := range longCommands {
		c := s.reader()
		c.do("GROUP "+carriedGroup, 211)
		// gonn takes this while it waits for the client to read.
		if _, err := c.conn.Write([]byte(command + "\r\nQUIT\r\n")); err != nil {
			t.Fatal(err)
		}
		if err := c.conn.(*tls.Conn).CloseWrite(); err != nil {
			t.Fatal(err)
		}
		c.expectLine(reply)
		if lines := c.block(); len(lines) < shortRange {
			t.Errorf("%s gives %d lines", command, len(lines))
		}
		c.expect(205)
	}
}
