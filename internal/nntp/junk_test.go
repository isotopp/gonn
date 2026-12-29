package nntp_test

import (
	"slices"
	"strings"
	"testing"
)

// An article for unknown groups gets the reply to an accepted one if it goes to
// junk. No peer is offered it, and none can ask for it.
func TestTransitToJunk(t *testing.T) {
	for _, on := range []bool{true, false} {
		s := newTestSite(t, siteOptions{junk: on})
		c := s.feed()
		for way, transfer := range transferWays {
			id := "<" + strings.ToLower(way) + "@example.net>"
			transfer(c, id, wire(feedArticle(id, "alt.unknown,sci.unknown", "body\r\n")), on)
			if s.stored(id) != on || !s.filed(id) {
				t.Errorf("junk %t, %s: stored %t, in history %t", on, way, s.stored(id), s.filed(id))
			}
			c.do("CHECK "+id, 438)
			c.do("STAT "+id, 430)
			c.do("HEAD "+id, 430)
		}
		if queued := s.delivery.list(); len(queued) != 0 {
			t.Errorf("junk %t: queued %q", on, queued)
		}
		counted := s.admission.Counters()
		if want := map[bool][2]int64{true: {2, 0}, false: {0, 2}}[on]; counted.Junked != want[0] || counted.Rejected != want[1] || counted.Accepted != 0 {
			t.Errorf("junk %t: %d in junk, %d rejected, %d accepted", on, counted.Junked, counted.Rejected, counted.Accepted)
		}
	}
}

// Each way in which a newsreader could come to junk: only an account whose
// pattern names it finds it, and nobody can post there.
func TestWhoReadsJunk(t *testing.T) {
	s := newTestSite(t, siteOptions{junk: true})
	const id, carried = "<unknown@example.net>", "<carried@example.net>"
	s.file(carried, carriedGroup, "body\r\n")
	c := s.feed()
	transferWays["IHAVE"](c, id, wire(feedArticle(id, "alt.unknown", "body\r\n")), true)

	for pattern, sees := range map[string]bool{"*": false, "*,!junk": false, "*,junk": true} {
		var err error
		if s.settings.Accounts, err = s.settings.Accounts.Change(t.TempDir(), "user.groups", []string{readerUser, pattern}); err != nil {
			t.Fatal(err)
		}
		s.access.Publish(s.settings)
		c := s.reader()
		for _, list := range []struct{ command, reply, line string }{
			{"LIST ACTIVE", "215 List of newsgroups follows", "junk 1 1 n"},
			{"LIST COUNTS", "215 List of newsgroups follows", "junk 1 1 1 n"},
			{"LIST NEWSGROUPS", "215 Group descriptions follow", "junk\tArticles for groups that this site does not carry."},
			{"NEWNEWS * 19700101 000000 GMT", newnewsReply, id},
		} {
			lines := c.doBlock(list.command, list.reply)
			if got := slices.Contains(lines, list.line); got != sees || len(lines) == 0 {
				t.Errorf("%q, %s: %q; want junk %t", pattern, list.command, lines, sees)
			}
		}
		if lines := c.doBlock("LIST ACTIVE.TIMES", "215 Group creation times follow"); slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "junk ") }) {
			t.Errorf("%q: junk has a creation time in %q", pattern, lines)
		}
		code := func(found, not int) int {
			if sees {
				return found
			}
			return not
		}
		for command, found := range map[string]int{"ARTICLE": 220, "HEAD": 221, "BODY": 222, "HDR Subject": 225} {
			c.do(command+" "+id, code(found, 430))
			if sees {
				c.block()
			}
		}
		c.do("STAT "+id, code(223, 430))
		c.do("GROUP junk", code(211, 411))
		c.do("LISTGROUP junk", code(211, 411))
		if sees {
			c.block()
			for command, found := range map[string]int{"ARTICLE 1": 220, "OVER 1-": 224, "XPAT Subject 1- *": 221} {
				if c.do(command, found); len(c.block()) == 0 {
					t.Errorf("%s in junk is empty", command)
				}
			}
		}
		for _, newsgroups := range []string{"junk", carriedGroup + ",junk"} {
			c.do("POST", 340)
			c.write(wire(groupPost("<post@example.net>", newsgroups, "")))
			c.expect(441)
		}
	}

	// An open session loses the group when junk is switched off.
	reading := s.reader()
	reading.do("GROUP "+carriedGroup, 211)
	s.settings.Junk = false
	s.access.Publish(s.settings)
	reading.do("GROUP junk", 411)
	reading.do("STAT "+id, 430)
}
