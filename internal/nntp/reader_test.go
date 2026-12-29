package nntp_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

// reader is a session in reader mode, logged in as the fixture reader.
func (s *testSite) reader() *client {
	s.t.Helper()
	c := s.switched(true)
	c.login(readerUser, readerSecret, 281)
	return c
}

// The control groups are in the lists of an account whose pattern selects
// them, with the status of a group that takes no posts.
func TestControlGroupsInTheLists(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	c := s.reader()
	expectLines(t, c.doBlock("LIST ACTIVE control.*", "215 List of newsgroups follows"))
	var err error
	if s.settings.Accounts, err = s.settings.Accounts.Change(t.TempDir(), "user.groups", []string{readerUser, "control.*,!control.newgroup"}); err != nil {
		t.Fatal(err)
	}
	s.access.Publish(s.settings)
	expectLines(t, c.doBlock("LIST ACTIVE", "215 List of newsgroups follows"),
		"control.cancel 0 1 n", "control.checkgroups 0 1 n", "control.rmgroup 0 1 n")
	expectLines(t, c.doBlock("LIST NEWSGROUPS control.c*", "215 Group descriptions follow"),
		"control.cancel\tCancel messages.", "control.checkgroups\tCheckgroups control messages.")
}

func TestReaderCommandsBeforeLogin(t *testing.T) {
	c := newTestSite(t, siteOptions{}).switched(true)
	c.do("MODE READER", 201)
	c.do("mode reader", 201)
	for _, command := range []string{"MODE", "MODE STREAM", "MODE READER now"} {
		c.write(command + "\r\n")
		c.expectLine("501 Expected MODE READER")
	}
	for _, command := range []string{
		"ARTICLE 1", "BODY 1", "DATE", "GROUP " + carriedGroup, "HDR Subject", "HEAD 1", "LAST", "LIST", "LISTGROUP",
		"NEWGROUPS 20260101 000000", "NEWNEWS * 20260101 000000", "NEXT", "OVER", "POST", "STAT 1", "XHDR Subject", "XOVER",
	} {
		c.write(command + "\r\n")
		c.expectLine("480 Authentication required")
	}
	for _, command := range []string{"IHAVE <id@example.net>", "CHECK <id@example.net>", "UNKNOWN"} {
		c.write(command + "\r\n")
		c.expectLine("500 Command unavailable")
	}
	// TAKETHIS is followed by an article, so it ends the session.
	c.write("TAKETHIS <id@example.net>\r\n")
	c.expectLine("500 Command unavailable")
	c.expectClosed()
}

func TestReaderCommandsAfterLogin(t *testing.T) {
	c := newTestSite(t, siteOptions{}).reader()
	c.do("MODE READER", 200)
	c.do("IHAVE <id@example.net>", 500)
	c.do("MODE STREAM", 501)
}

// GROUP and LISTGROUP of RFC 3977 §6.1.1 and §6.1.2, over the groups the
// reader may see.
func TestReaderGroupSelection(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	s.file("<one@example.net>", carriedGroup, "one\r\n")
	s.file("<two@example.net>", carriedGroup+","+hiddenGroup, "two\r\n")
	s.file("<three@example.net>", carriedGroup, "three\r\n")
	c := s.reader()

	c.do("LISTGROUP", 412)
	for _, command := range []string{"GROUP", "GROUP " + carriedGroup + " 1-", "GROUP bad..name", "LISTGROUP bad..name"} {
		c.write(command + "\r\n")
		c.expectLine("501 Invalid group arguments")
	}
	for _, command := range []string{"LISTGROUP " + carriedGroup + " x", "LISTGROUP " + carriedGroup + " 0", "LISTGROUP " + carriedGroup + " -2"} {
		c.write(command + "\r\n")
		c.expectLine("501 Invalid article range")
	}
	for _, group := range []string{hiddenGroup, "local.unknown", "other.group"} {
		c.write("GROUP " + group + "\r\n")
		c.expectLine("411 No such newsgroup")
	}
	c.exchange("GROUP "+emptyGroup, "211 0 1 0 "+emptyGroup)
	c.exchange("GROUP "+carriedGroup, "211 3 1 3 "+carriedGroup)
	expectLines(t, c.doBlock("LISTGROUP", "211 3 1 3 "+carriedGroup), "1", "2", "3")
	expectLines(t, c.doBlock("LISTGROUP "+carriedGroup+" 2-", "211 3 1 3 "+carriedGroup), "2", "3")
	expectLines(t, c.doBlock("LISTGROUP "+carriedGroup+" 2", "211 3 1 3 "+carriedGroup), "2")
	expectLines(t, c.doBlock("LISTGROUP "+carriedGroup+" 3-1", "211 3 1 3 "+carriedGroup))
	expectLines(t, c.doBlock("LISTGROUP "+emptyGroup, "211 0 1 0 "+emptyGroup))
	// A failed selection keeps the current group.
	c.do("GROUP "+hiddenGroup, 411)
	expectLines(t, c.doBlock("LISTGROUP", "211 0 1 0 "+emptyGroup))
}

// LIST ACTIVE, NEWSGROUPS and OVERVIEW.FMT of RFC 3977 §7.6 and RFC 6048,
// over the groups the reader may see.
func TestReaderList(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	s.file("<one@example.net>", carriedGroup, "one\r\n")
	s.file("<two@example.net>", carriedGroup, "two\r\n")
	c := s.reader()
	all := []string{carriedGroup + " 2 1 y", emptyGroup + " 0 1 y", moderatedGroup + " 0 1 n"}
	expectLines(t, c.doBlock("LIST", "215 List of newsgroups follows"), all...)
	expectLines(t, c.doBlock("list active", "215 List of newsgroups follows"), all...)
	expectLines(t, c.doBlock("LIST ACTIVE local.*,!local.e*", "215 List of newsgroups follows"), all[0], all[2])
	expectLines(t, c.doBlock("LIST ACTIVE *,!local.*,local.carri?d", "215 List of newsgroups follows"), all[0])
	expectLines(t, c.doBlock("LIST ACTIVE "+hiddenGroup, "215 List of newsgroups follows"))
	// RFC 3977 §7.6.6: name, TAB, description, for the visible groups
	// with one; " (Moderated)" for a moderated group (RFC 5537 §4.2).
	newsgroups := []string{carriedGroup + "\t" + carriedDescription, moderatedGroup + "\tAnnouncements (Moderated)"}
	expectLines(t, c.doBlock("LIST NEWSGROUPS", "215 Group descriptions follow"), newsgroups...)
	expectLines(t, c.doBlock("list newsgroups local.*,!local.c*", "215 Group descriptions follow"), newsgroups[1])
	expectLines(t, c.doBlock("LIST NEWSGROUPS "+hiddenGroup+","+emptyGroup, "215 Group descriptions follow"))
	c.do("LIST NEWSGROUPS local.[a-z]*", 501)
	expectLines(t, c.doBlock("LIST OVERVIEW.FMT", "215 Overview format follows"),
		"Subject:", "From:", "Date:", "Message-ID:", "References:", ":bytes", ":lines")
	for _, wildmat := range []string{"local.*,,local.carried", "!local.*", "local.[a-z]*", `local.\*`, "local.*,!", "a!b", "local.\xff"} {
		c.write("LIST ACTIVE " + wildmat + "\r\n")
		c.expectLine("501 Invalid wildmat")
	}
	c.do("LIST OVERVIEW.FMT extra", 501)
	c.write("LIST DISTRIBUTIONS\r\n")
	c.expectLine("501 Unknown LIST keyword")
}

// OVER of RFC 3977 §8.3, by range and by the current article.
func TestReaderOverview(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	s.file("<one@example.net>", carriedGroup, "one\r\n")
	s.file("<two@example.net>", carriedGroup, "two\r\nlines\r\n")
	c := s.reader()
	c.write("OVER 1-\r\n")
	c.expectLine("412 No newsgroup selected")
	c.do("OVER <one@example.net>", 503)
	c.do("GROUP "+emptyGroup, 211)
	c.write("OVER\r\n")
	c.expectLine("420 Current article number is invalid")
	c.do("GROUP "+carriedGroup, 211)
	rows := c.doBlock("OVER 1-", "224 Overview information follows")
	if len(rows) != 2 {
		t.Fatalf("overview rows %q", rows)
	}
	for i, id := range []string{"<one@example.net>", "<two@example.net>"} {
		fields := strings.Split(rows[i], "\t")
		if len(fields) != 8 || fields[0] != string(rune('1'+i)) || fields[1] != "Fixture "+id || fields[4] != id ||
			fields[7] != string(rune('1'+i)) {
			t.Fatalf("overview row %d = %q", i+1, fields)
		}
	}
	expectLines(t, c.doBlock("OVER", "224 Overview information follows"), rows[0])
	expectLines(t, c.doBlock("XOVER 2", "224 Overview information follows"), rows[1])
	c.write("OVER 3-\r\n")
	c.expectLine("423 No articles in that range")
	c.do("OVER 2-1", 423)
	for _, bad := range []string{"OVER +1", "OVER 1-x", "OVER 0"} {
		c.write(bad + "\r\n")
		c.expectLine("501 Invalid article range")
	}
}

// An empty range or a number not in the group: OVER answers 423 (RFC 3977
// §8.3.2), XOVER answers 420 (RFC 2980 §2.8), as XHDR does.
func TestReaderOverviewEmptyRange(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	s.file("<one@example.net>", carriedGroup, "one\r\n")
	c := s.reader()
	c.do("GROUP "+carriedGroup, 211)
	for _, args := range []string{"2", "2-", "999999999", "2-1"} {
		c.write("OVER " + args + "\r\n")
		c.expectLine("423 No articles in that range")
		c.write("XOVER " + args + "\r\n")
		c.expectLine("420 No articles in that range")
	}
	c.do("GROUP "+emptyGroup, 211)
	c.do("OVER 1-", 423)
	c.do("XOVER 1-", 420)
	// Without a current article both keep 420.
	c.do("OVER", 420)
	c.do("XOVER", 420)
}

// ARTICLE, HEAD, BODY and STAT of RFC 3977 §6.2, by Message-ID, by number
// and by the current article. An article is found only through a group the
// reader may see, and its Xref lists only those.
func TestReaderRetrieval(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	const one, both, hidden = "<one@example.net>", "<both@example.net>", "<hidden@example.net>"
	s.file(one, carriedGroup, ".dotted body\r\n")
	s.file(hidden, hiddenGroup, "hidden\r\n")
	s.file(both, hiddenGroup+","+carriedGroup, "both\r\n")
	c := s.reader()

	c.write("STAT 1\r\n")
	c.expectLine("412 No newsgroup selected")
	c.do("STAT", 412)
	c.exchange("STAT "+one, "223 0 "+one+" Article exists")
	c.write("STAT " + hidden + "\r\n")
	c.expectLine("430 No article with that Message-ID")
	c.do("STAT <unknown@example.net>", 430)
	// <x.y> is a message-id of RFC 3977 §9.8, though no article can have it
	// (RFC 5536 §3.1.3), so it is unknown, not a syntax error (§6.2).
	for _, command := range []string{"ARTICLE", "BODY", "HEAD", "STAT"} {
		c.exchange(command+" <x.y>", "430 No article with that Message-ID")
		c.exchange(command+" <x y>", "501 Expected an article number or Message-ID")
		c.exchange(command+" x.y", "501 Expected an article number or Message-ID")
	}
	for _, command := range []string{"OVER", "XOVER"} {
		c.exchange(command+" <x.y>", "503 Overview by Message-ID unavailable")
		c.exchange(command+" <x y>", "501 Invalid article range")
	}
	for _, bad := range []string{"STAT x", "STAT 0", "STAT -1", "ARTICLE 1-2"} {
		c.write(bad + "\r\n")
		c.expectLine("501 Expected an article number or Message-ID")
	}

	c.do("GROUP "+carriedGroup, 211)
	c.exchange("STAT", "223 1 "+one+" Article exists")
	c.write("STAT 3\r\n")
	c.expectLine("423 No article with that number")
	c.exchange("STAT 2", "223 2 "+both+" Article exists")
	// STAT by number moves the current article; by Message-ID it does not.
	c.exchange("STAT "+one, "223 0 "+one+" Article exists")
	c.exchange("STAT", "223 2 "+both+" Article exists")

	article := c.doBlock("ARTICLE 1", "220 1 "+one+" Article follows")
	if !slices.Contains(article, "Xref: "+pathIdentity+" "+carriedGroup+":1") || article[len(article)-1] != ".dotted body" {
		t.Fatalf("article %q", article)
	}
	head := c.doBlock("HEAD 2", "221 2 "+both+" Headers follow")
	if !slices.Contains(head, "Xref: "+pathIdentity+" "+carriedGroup+":2") || slices.Contains(head, "") {
		t.Fatalf("head %q lists the hidden group or a body", head)
	}
	expectLines(t, c.doBlock("BODY", "222 2 "+both+" Body follows"), "both")
	expectLines(t, c.doBlock("BODY "+one, "222 0 "+one+" Body follows"), ".dotted body")

	c.do("GROUP "+emptyGroup, 211)
	c.write("STAT\r\n")
	c.expectLine("420 Current article number is invalid")
}

// POST of RFC 3977 §6.3.1: 340, then 240 once the post is filed and synced,
// or 441.
func TestReaderPost(t *testing.T) {
	syncErr := make(chan error, 1)
	s := newTestSite(t, siteOptions{syncNow: func(context.Context) error {
		select {
		case err := <-syncErr:
			return err
		default:
			return nil
		}
	}})
	c := s.reader()
	post := func(id, newsgroups, body string) string {
		return "From: Reader <reader@example.net>\r\nNewsgroups: " + newsgroups + "\r\nSubject: Post " + id +
			"\r\nMessage-ID: " + id + "\r\n\r\n" + body
	}
	c.do("POST now", 501)
	const posted = "<posted@example.net>"
	c.do("POST", 340)
	c.write(wire(post(posted, carriedGroup, "posted\r\n")))
	c.expectLine("240 Article received " + posted)
	if !s.filed(posted) || !slices.Equal(s.delivery.list(), []string{" " + posted}) {
		t.Fatalf("post not filed and queued: %q", s.delivery.list())
	}
	c.exchange("GROUP "+carriedGroup, "211 1 1 1 "+carriedGroup)

	for name, test := range map[string]struct {
		raw   string
		reply string
	}{
		"hidden group": {post("<hidden@example.net>", hiddenGroup, "x\r\n"), "441 Posting failed: "},
		"duplicate":    {post(posted, carriedGroup, "again\r\n"), "441 Posting failed: "},
		"no headers":   {"\r\nbody only\r\n", "441 Posting failed: "},
		"too large":    {post("<large@example.net>", carriedGroup, strings.Repeat("x", maxArticleBytes)+"\r\n"), "441 Posting failed: article exceeds"},
	} {
		c.do("POST", 340)
		c.write(wire(test.raw))
		if reply := c.line(); !strings.HasPrefix(reply, test.reply) {
			t.Fatalf("%s: reply %q, want %q", name, reply, test.reply)
		}
	}

	// A post whose sync round fails stays filed, but is not confirmed.
	const unsynced = "<unsynced@example.net>"
	syncErr <- errors.New("sync failed")
	c.do("POST", 340)
	c.write(wire(post(unsynced, carriedGroup, "unsynced\r\n")))
	c.expectLine("441 Posting temporarily unavailable")
	if !s.filed(unsynced) {
		t.Fatal("unsynced post was not filed")
	}
}

// exchange sends a command and checks its whole reply line.
func (c *client) exchange(command, reply string) {
	c.t.Helper()
	c.write(command + "\r\n")
	c.expectLine(reply)
}

func expectLines(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("got lines %q, want %q", got, want)
	}
}
