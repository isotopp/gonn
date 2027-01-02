package nntp_test

import (
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/counters"
)

// waitForCount waits until a number that a session writes at its end is there.
func waitForCount(t *testing.T, what string, want int64, count func() int64) {
	t.Helper()
	for deadline := time.Now().Add(closeWait); count() != want; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s: %d, want %d", what, count(), want)
		}
	}
}

// Each command of a newsreader counts once, in its group and with its result. What it
// sends before the login does not count.
func TestCommandsOfNewsreadersAreCounted(t *testing.T) {
	t.Parallel()
	state := admissionstate.New(nil)
	s := newTestSite(t, siteOptions{state: state})
	s.file("<one@example.net>", carriedGroup, "one\r\n")
	c := s.switched(true)
	c.do("STAT <one@example.net>", 480)
	c.login(readerUser, readerSecret, 281)

	c.do("GROUP "+carriedGroup, 211)
	c.do("NEXT", 421)
	c.do("STAT 1", 223)
	c.do("STAT 9", 423) // That there is none is an answer.
	c.doBlock("OVER 1", "224 Overview information follows")
	c.doBlock("LIST COUNTS", countsReply)
	c.do("DATE", 111)
	c.do("NONSENSE", 500)
	state.SetLowSpace("test", 0, 0)
	c.do("POST", 340)
	c.write(wire(groupPost("<post@example.net>", carriedGroup, "")))
	c.expectLine("441 Posting temporarily unavailable")

	c.write("XPAT Subject 1- *\r\n") // It has the only search of the account until its result is read.
	c.line()
	other := s.reader()
	other.do("GROUP "+carriedGroup, 211)
	s.service.SetSearchWait(time.Millisecond)
	other.do("XPAT Subject 1- *", 403)
	c.block()
	c.write("ARTICLE 1\r\n")
	c.line()
	_ = c.conn.Close() // In the middle of the article.

	type key struct {
		command counters.ReaderCommand
		result  counters.ReaderResult
	}
	want := map[key]int64{
		{counters.ReaderGroup, counters.ReaderOK}: 3, {counters.ReaderArticle, counters.ReaderOK}: 2, {counters.ReaderArticle, counters.ReaderAborted}: 1,
		{counters.ReaderOverview, counters.ReaderOK}: 1, {counters.ReaderList, counters.ReaderOK}: 1, {counters.ReaderOther, counters.ReaderOK}: 2,
		{counters.ReaderPost, counters.ReaderFailed}: 1, {counters.ReaderSearch, counters.ReaderOK}: 1, {counters.ReaderSearch, counters.ReaderBusy}: 1,
	}
	waitForCount(t, "articles broken off", 1, func() int64 {
		return s.service.Connections().Commands[counters.ReaderArticle].Results[counters.ReaderAborted]
	})
	for i, read := range s.service.Connections().Commands {
		command := counters.ReaderCommand(i)
		for result, got := range read.Results {
			if want := want[key{command, counters.ReaderResult(result)}]; got != want {
				t.Errorf("%s, %s: %d, want %d", command, counters.ReaderResult(result), got, want)
			}
		}
		timed := int64(0)
		if command.Timed() {
			timed = read.Results[counters.ReaderOK]
		}
		if read.Duration.Count != timed {
			t.Errorf("%s: %d were timed, want %d", command, read.Duration.Count, timed)
		}
	}
}

// An article that a peer begins to send and does not end counts for the peer, with both
// commands. One that ends, and a session that ends between articles, do not.
func TestTransfersThatThePeerBreaksOff(t *testing.T) {
	t.Parallel()
	const id = "<half@example.net>"
	for i, begin := range []func(*client){
		func(c *client) { c.do("IHAVE "+id, 335) },
		func(c *client) { c.write("TAKETHIS " + id + "\r\n") },
	} {
		s := newTestSite(t, siteOptions{})
		c := s.feed()
		c.do("IHAVE <whole@example.net>", 335)
		c.write(wire(feedArticle("<whole@example.net>", carriedGroup, "x\r\n")))
		c.expectLine("235 Article transferred")
		begin(c)
		c.write("Subject: Half\r\nFrom: ")
		if got := s.service.BrokenOff(feedPeer); got != 0 {
			t.Errorf("way %d: %d before the end", i, got)
		}
		_ = c.conn.Close()
		waitForCount(t, "articles broken off", 1, func() int64 { return s.service.BrokenOff(feedPeer) })
		quiet := s.feed()
		quiet.do("QUIT", 205)
		quiet.expectClosed()
		if got := s.service.BrokenOff(feedPeer); got != 1 {
			t.Errorf("way %d: %d after a session that ended well", i, got)
		}
	}
}
