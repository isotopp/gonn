package nntp_test

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/searchlimit"
)

const (
	xpatRoot    = "<root@example.net>"
	xpatReply   = "<reply@example.net>"
	xpatOther   = "<other@example.net>"
	xpatHidden  = "<secret@example.net>"
	xpatSubject = "=?UTF-8?Q?Gr=C3=BC=C3=9Fe_vom?= =?UTF-8?Q?_Fahrradhelm?="
	xpatFrom    = "=?ISO-8859-1?Q?J=FCrgen_M=FCller?= <juergen@example.net>"
)

// xpatSite holds articles 1 to 3 in the carried group, the first with
// encoded headers and the second an answer to it, and one in a group the
// reader may not see.
func xpatSite(t *testing.T) *testSite {
	s := newTestSite(t, siteOptions{})
	for _, a := range []struct{ id, group, subject, from, extra string }{
		{xpatRoot, carriedGroup, xpatSubject, xpatFrom, ""},
		{xpatReply, carriedGroup, "Re: about Foo and  bar", "Ann Foo <ann@example.org>", "References: " + xpatRoot + "\r\n"},
		{xpatOther, carriedGroup, "f\xfcr C", "bob@example.org", "X-Extra: more foo\r\nReferences: <x@example.net>\r\n\t<y@example.net>\r\n"},
		{xpatHidden, hiddenGroup, "Foo hidden", "Foo <foo@example.net>", ""},
	} {
		raw := feedArticle(a.id, a.group, "one\r\ntwo\r\n")
		raw = strings.Replace(raw, "Subject: Fixture "+a.id+"\r\n", "Subject: "+a.subject+"\r\n"+a.extra, 1)
		raw = strings.Replace(raw, "From: Poster <poster@example.net>", "From: "+a.from, 1)
		s.fileRaw(a.id, raw)
	}
	return s
}

const xpatFollows = "221 Headers follow"

// XPAT of RFC 2980 §2.9 over a range, with the patterns that Thunderbird
// sends for a subject and an author, and slrn for the answers to an
// article. A line is the one that XHDR gives, also when only the decoded
// value matches.
func TestReaderXPAT(t *testing.T) {
	c := xpatSite(t).reader()
	c.do("GROUP "+carriedGroup, 211)
	root, reply, other := "1 "+xpatSubject, "2 Re: about Foo and  bar", "3 f\xfcr C"
	for _, test := range []struct {
		command string
		want    []string
	}{
		{"XPAT SUBJECT 1- *[Ff][Oo][Oo]*", []string{reply}},
		{"XPAT FROM 1- *[Ff][Oo][Oo]*", []string{"2 Ann Foo <ann@example.org>"}},
		{"XPAT FROM 1- *[Ee][Xx][Aa][Mm][Pp][Ll][Ee].[Oo][Rr][Gg]*", []string{"2 Ann Foo <ann@example.org>", "3 bob@example.org"}},
		{"XPAT References 1- *" + xpatRoot + "*", []string{"2 " + xpatRoot}},
		// The decoded value, across two encoded words and in the pattern's
		// UTF-8 for another character set.
		{"XPAT SUBJECT 1- *[Gg][Rr][Üü][ß][Ee] [Vv][Oo][Mm] [Ff][Aa]*", []string{root}},
		{"XPAT SUBJECT 1- *helm", []string{root}},
		{"XPAT FROM 1- *[Mm][Üü][Ll][Ll][Ee][Rr]*", []string{"1 " + xpatFrom}},
		{"XPAT Subject 1- für*", []string{other}},
		// The raw one.
		{"XPAT Subject 1- *=C3=9Fe_*", []string{root}},
		// The case counts, except in the command and the field.
		{"xpat subject 1- *foo*", nil},
		{"XPAT Subject 1- *Foo*", []string{reply}},
		// The whole value has to match.
		{"XPAT Subject 1- Foo", nil},
		// Several patterns are one, with single blanks.
		{"XPAT Subject 1- Re: about  \tFoo*", []string{reply}},
		{"XPAT Subject 1- *Foo* f*", nil},
		{"XPAT Subject 1- *Foo and ?bar", []string{reply}},
		// Ranges.
		{"XPAT Subject 1-2 *", []string{root, reply}},
		{"XPAT Subject 3 *", []string{other}},
		// An article without the field has no line, as with XHDR.
		{"XPAT References 1- *", []string{"2 " + xpatRoot, "3 <x@example.net> <y@example.net>"}},
		// Fields outside the overview, and its metadata items.
		{"XPAT X-Extra 1- *foo", []string{"3 more foo"}},
		{"XPAT :lines 1- 2", []string{"1 2", "2 2", "3 2"}},
		{"XPAT Message-ID 1- *other*", []string{"3 " + xpatOther}},
		// A range without articles is an empty result, too.
		{"XPAT Subject 4- *", nil},
		{"XPAT Subject 2-1 *", nil},
		// So is a pattern that is not finished.
		{"XPAT Subject 1- *[Ff", nil},
	} {
		if got := c.doBlock(test.command, xpatFollows); fmt.Sprintf("%q", got) != fmt.Sprintf("%q", test.want) {
			t.Errorf("%s gives %q, want %q", test.command, got, test.want)
		}
	}
	c.do("GROUP "+emptyGroup, 211)
	expectLines(t, c.doBlock("XPAT Subject 1- *", xpatFollows))
}

// XPAT by Message-ID needs no group, and its line starts with the
// Message-ID, as that of XHDR does.
func TestReaderXPATByMessageID(t *testing.T) {
	c := xpatSite(t).reader()
	expectLines(t, c.doBlock("XPAT Subject "+xpatRoot+" *[Hh]elm*", xpatFollows), xpatRoot+" "+xpatSubject)
	expectLines(t, c.doBlock("XPAT :lines "+xpatRoot+" 2", xpatFollows), xpatRoot+" 2")
	expectLines(t, c.doBlock("XPAT Subject "+xpatRoot+" *foo*", xpatFollows))
	expectLines(t, c.doBlock("XPAT References "+xpatRoot+" *", xpatFollows))
}

func TestReaderXPATErrors(t *testing.T) {
	c := xpatSite(t).reader()
	const syntax = "501 Expected a field name, a range or Message-ID, and a pattern"
	for _, test := range []struct{ command, want string }{
		{"XPAT", syntax},
		{"XPAT Subject", syntax},
		{"XPAT Subject 1-", syntax},
		{"XPAT Subject " + xpatRoot + " \t", syntax},
		{"XPAT Sub:ject 1- *", syntax},
		{"XPAT Subject x *", "501 Invalid article range"},
		{"XPAT Subject 0 *", "501 Invalid article range"},
		{"XPAT :x-article-number 1- *", "503 XPAT not permitted on :x-article-number"},
		{"XPAT Subject 1- *", "412 No newsgroup selected"},
		{"XPAT Subject <unknown@example.net> *", "430 No article with that Message-ID"},
		// An article or group the reader may not see is unknown.
		{"XPAT Subject " + xpatHidden + " *", "430 No article with that Message-ID"},
		{"GROUP " + hiddenGroup, "411 No such newsgroup"},
		{"XPAT Subject 1- *Foo*", "412 No newsgroup selected"},
	} {
		c.exchange(test.command, test.want)
	}
}

// Transit does not offer XPAT, as it does not offer XHDR, and reader mode
// needs TLS and a login for it.
func TestXPATNeedsAReader(t *testing.T) {
	s := xpatSite(t)
	for _, m := range modes {
		for state, name := range sessionStates {
			if m == readerMode && state == loggedInState {
				continue
			}
			c := s.session(m, state)
			want := s.session(m, state)
			c.write("XPAT Subject " + xpatRoot + " *\r\n")
			want.write("XHDR Subject " + xpatRoot + "\r\n")
			if got, want := c.line(), want.line(); got != want {
				t.Errorf("%s %s: XPAT gets %q, XHDR %q", m, name, got, want)
			}
		}
	}
}

// XPAT reads a group in batches, several articles at once. The lines come
// in the order of the numbers all the same, and a command that the client
// has sent ahead is answered next.
func TestReaderXPATKeepsTheOrder(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	const count = 700
	var want []string
	for i := 1; i <= count; i++ {
		id := fmt.Sprintf("<%d@example.net>", i)
		s.file(id, carriedGroup, "x\r\n")
		if i%10 == 7 {
			want = append(want, fmt.Sprintf("%d Fixture %s", i, id))
		}
	}
	c := s.reader()
	c.do("GROUP "+carriedGroup, 211)
	wait := c.writeAsync("XPAT Subject 1- *7@*\r\nSTAT 1\r\n")
	c.expectLine(xpatFollows)
	expectLines(t, c.block(), want...)
	c.expect(223)
	if err := wait(); err != nil {
		t.Fatal(err)
	}
}

// One search of an account runs at a time. Another waits for it, for a
// while, and then gets 403, after which the session goes on. A session that
// waits ends as soon as its client goes.
func TestReaderXPATRunsOnceForAnAccount(t *testing.T) {
	s := xpatSite(t)
	start := func() *client {
		c := s.reader()
		c.do("GROUP "+carriedGroup, 211)
		return c
	}
	first, second, third := start(), start(), start()
	// The connections buffer nothing, so this search lasts until its
	// result is read.
	first.write("XPAT Subject 1- *Foo*\r\n")
	first.expectLine(xpatFollows)

	s.service.SetSearchWait(time.Millisecond)
	second.exchange("XPAT Subject 1- *", "403 Too many searches at once; try again later")
	// By Message-ID it reads one article, and need not wait.
	expectLines(t, second.doBlock("XPAT Subject "+xpatOther+" *", xpatFollows), xpatOther+" f\xfcr C")

	s.service.SetSearchWait(sessionWait)
	third.write("XPAT Subject 1- *\r\n")
	s.waitForSearches(2)
	_ = third.raw.Close()
	s.waitForSearches(1)

	second.write("XPAT Subject 1- *Foo*\r\n")
	s.waitForSearches(2)
	expectLines(t, first.block(), "2 Re: about Foo and  bar")
	second.expectLine(xpatFollows)
	expectLines(t, second.block(), "2 Re: about Foo and  bar")
	s.waitForSearches(0)
}

// A client that does not read its result keeps no place from other accounts,
// neither at the first lines nor at later ones.
func TestReaderXPATLeavesItsPlaceToOthersWhileItWrites(t *testing.T) {
	s := newTestSite(t, siteOptions{})
	// The lines of these are more than one write.
	const count = 200
	for i := range count {
		s.fileRaw(fmt.Sprintf("<%d@example.net>", i), strings.Replace(feedArticle(fmt.Sprintf("<%d@example.net>", i), carriedGroup, "x\r\n"),
			"Subject: Fixture", "Subject: "+strings.Repeat("long ", 180)+"Fixture", 1))
	}
	c := s.reader()
	c.do("GROUP "+carriedGroup, 211)
	c.write("XPAT Subject 1- *\r\n")
	limit := s.service.SearchLimit()
	limit.SetWait(sessionWait)
	othersSearch := func() {
		t.Helper()
		var others []*searchlimit.Search
		for i := range searchlimit.MaxSearches {
			ctx, cancel := context.WithTimeout(t.Context(), closeWait)
			defer cancel()
			search, err := limit.Begin(ctx, searchlimit.XPAT, fmt.Sprint("other", i))
			if err != nil {
				t.Fatalf("search %d of other accounts: %v", i, err)
			}
			others = append(others, search)
		}
		for _, search := range others {
			search.End()
		}
	}
	s.waitForSearches(1)
	othersSearch()
	c.expectLine(xpatFollows)
	c.line()
	othersSearch()
	if lines := c.block(); len(lines) != count-1 {
		t.Errorf("%d more lines", len(lines))
	}
	s.waitForSearches(0)
}

// Headers can be as long as an article. While the client takes the first lines, a
// search holds only a few of the others, and still gives all of them in order.
func TestReaderXPATHoldsFewLongLines(t *testing.T) {
	s := newTestSite(t, siteOptions{maxBytes: 1 << 20})
	const count, size = 40, 100 << 10
	long := strings.Repeat("\r\n "+strings.Repeat("x", 70), size/73)
	for i := 1; i <= count; i++ {
		id := fmt.Sprintf("<%d@example.net>", i)
		value := fmt.Sprint("short", i)
		if i%4 != 0 {
			value += long
		}
		s.fileRaw(id, strings.Replace(feedArticle(id, carriedGroup, "x\r\n"), "Subject: ", "X-Long: "+value+"\r\nSubject: ", 1))
	}
	c := s.reader()
	c.do("GROUP "+carriedGroup, 211)
	inUse := func() int64 {
		runtime.GC()
		var memory runtime.MemStats
		runtime.ReadMemStats(&memory)
		return int64(memory.HeapAlloc)
	}
	before := inUse()
	c.write("XPAT X-Long 1- *\r\n")
	// The connections buffer nothing, so the search now waits for the client.
	c.expectLine(xpatFollows)
	if held := inUse() - before; held > count*size/4 {
		t.Errorf("the search holds %d kB while its client reads", held>>10)
	}
	for i := 1; i <= count; i++ {
		line := c.line()
		if !strings.HasPrefix(line, fmt.Sprintf("%d short%d", i, i)) || (len(line) > size/2) != (i%4 != 0) {
			t.Fatalf("line %d is %.40q, with %d bytes", i, line, len(line))
		}
	}
	c.expectLine(".")
	s.waitForSearches(0)
}

// waitForSearches waits until n searches run or wait.
func (s *testSite) waitForSearches(n int) {
	s.t.Helper()
	for deadline := time.Now().Add(closeWait); s.service.Searches() != n; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			s.t.Fatalf("%d searches run or wait, want %d", s.service.Searches(), n)
		}
	}
}
