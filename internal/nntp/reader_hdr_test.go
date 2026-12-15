package nntp_test

import (
	"context"
	"strings"
	"testing"

	"gonn/internal/admission"
	"gonn/internal/counters"
	"gonn/internal/nntp"
)

// fileWithHeaders files a feed article with extra header lines after the
// mandatory ones.
func (s *testSite) fileWithHeaders(id, newsgroups, extra, body string) {
	s.t.Helper()
	s.fileRaw(id, strings.Replace(feedArticle(id, newsgroups, body), "\r\n\r\n", "\r\n"+extra+"\r\n\r\n", 1))
}

// fileRaw files raw as a feed article.
func (s *testSite) fileRaw(id, raw string) {
	s.t.Helper()
	disposition, err := s.admission.File(context.Background(), admission.Transfer{Peer: feedPeer, Identities: []string{feedIdentity}, PathIdentity: pathIdentity}, id, []byte(raw))
	if disposition != counters.TransferAccepted {
		s.t.Fatalf("file %s: %v, %v", id, disposition, err)
	}
}

// overviewFields returns the overview line of article number in the
// current group, split at its TABs.
func (c *client) overviewFields(number string) []string {
	c.t.Helper()
	rows := c.doBlock("OVER "+number, "224 Overview information follows")
	if len(rows) != 1 {
		c.t.Fatalf("OVER %s = %q", number, rows)
	}
	return strings.Split(rows[0], "\t")
}

const (
	hdrRich   = "<rich@example.net>"
	hdrPlain  = "<plain@example.net>"
	hdrHidden = "<hidden@example.net>"
	// hdrExtra repeats X-Repeat, folds X-Folded with a TAB, has a TAB
	// inside X-Tab, an empty X-Empty, and a Lines header that does not
	// match the body.
	hdrExtra = "X-Repeat: first\r\n" +
		"X-Folded: one\r\n\ttwo\r\n" +
		"X-Tab: a\tb\r\n" +
		"X-Empty:\r\n" +
		"Lines: 99\r\n" +
		"Organization: Example\r\n" +
		"X-Repeat: second"
)

// hdrSite holds articles 1 (hdrRich) and 2 (hdrPlain, two body lines) in
// the carried group, and one in a group the reader may not see.
func hdrSite(t *testing.T) *client {
	s := newTestSite(t, nntp.ReaderRole, siteOptions{})
	s.fileWithHeaders(hdrRich, carriedGroup, hdrExtra, "one\r\n")
	s.file(hdrPlain, carriedGroup, "two\r\nlines\r\n")
	s.file(hdrHidden, hiddenGroup, "hidden\r\n")
	return s.reader()
}

// HDR of RFC 3977 §8.5 in its three forms: by Message-ID, by range and
// for the current article.
func TestReaderHDR(t *testing.T) {
	c := hdrSite(t)

	// §8.5.2: the Message-ID form works without a group, with number 0;
	// the field name is case-insensitive.
	expectLines(t, c.doBlock("HDR Subject "+hdrRich, "225 Headers follow"), "0 Fixture "+hdrRich)
	expectLines(t, c.doBlock("hdr SUBJECT "+hdrRich, "225 Headers follow"), "0 Fixture "+hdrRich)
	expectLines(t, c.doBlock("HDR message-id "+hdrPlain, "225 Headers follow"), "0 "+hdrPlain)

	c.do("GROUP "+carriedGroup, 211)
	// The number stays 0 by Message-ID with a group selected.
	expectLines(t, c.doBlock("HDR Subject "+hdrPlain, "225 Headers follow"), "0 Fixture "+hdrPlain)
	// By range: one line per existing article.
	expectLines(t, c.doBlock("HDR Subject 1-", "225 Headers follow"), "1 Fixture "+hdrRich, "2 Fixture "+hdrPlain)
	expectLines(t, c.doBlock("HDR Subject 1-2", "225 Headers follow"), "1 Fixture "+hdrRich, "2 Fixture "+hdrPlain)
	expectLines(t, c.doBlock("HDR Subject 2", "225 Headers follow"), "2 Fixture "+hdrPlain)
	// The current article: the first after GROUP, then the one STAT
	// selects.
	expectLines(t, c.doBlock("HDR Subject", "225 Headers follow"), "1 Fixture "+hdrRich)
	c.do("STAT 2", 223)
	expectLines(t, c.doBlock("HDR Subject", "225 Headers follow"), "2 Fixture "+hdrPlain)
}

// HDR's contents (RFC 3977 §8.5.2): the first occurrence only, CRLF
// removed and each TAB made a space, an empty line for a missing or empty
// header, headers outside the overview, and :bytes and :lines computed.
func TestReaderHDRContents(t *testing.T) {
	c := hdrSite(t)
	c.do("GROUP "+carriedGroup, 211)
	for _, test := range []struct{ command, want string }{
		{"HDR X-Repeat 1", "1 first"},
		{"HDR X-Repeat " + hdrRich, "0 first"},
		{"HDR x-folded 1", "1 one two"},
		{"HDR X-Tab 1", "1 a b"},
		{"HDR X-Missing 1", "1 "},
		{"HDR X-Empty 1", "1 "},
		{"HDR X-Missing " + hdrRich, "0 "},
		{"HDR Organization 1", "1 Example"},
		// A header is taken unchanged, a metadata item computed.
		{"HDR Lines 1", "1 99"},
		{"HDR :lines 1", "1 1"},
		{"HDR :LINES 2", "2 2"},
		{"HDR :lines " + hdrPlain, "0 2"},
		// Xref names the reader's groups, as HEAD does.
		{"HDR Xref 1", "1 news.example " + carriedGroup + ":1"},
	} {
		expectLines(t, c.doBlock(test.command, "225 Headers follow"), test.want)
	}
	expectLines(t, c.doBlock("HDR X-Repeat 1-2", "225 Headers follow"), "1 first", "2 ")

	// :bytes and :lines agree with OVER.
	for _, number := range []string{"1", "2"} {
		fields := c.overviewFields(number)
		expectLines(t, c.doBlock("HDR :bytes "+number, "225 Headers follow"), number+" "+fields[6])
		expectLines(t, c.doBlock("HDR :lines "+number, "225 Headers follow"), number+" "+fields[7])
	}
	fields := c.overviewFields("2")
	expectLines(t, c.doBlock("HDR :bytes "+hdrPlain, "225 Headers follow"), "0 "+fields[6])
}

// HDR, XHDR and OVER keep every byte of a header's content except the
// CRLF pairs, and make each TAB one space (RFC 3977 §8.5.2, §8.3.2). The
// one space after the colon is not content (§3.6); further blanks, also
// at the end, are.
func TestReaderHeaderContentsKeepBlanks(t *testing.T) {
	const id = "<blanks@example.net>"
	s := newTestSite(t, nntp.ReaderRole, siteOptions{})
	raw := strings.Replace(feedArticle(id, carriedGroup, "body\r\n"), "Subject: Fixture "+id+"\r\n",
		"Subject:  two  blanks\r\n\t  \tfolded \t\r\n"+
			"References: <a@example.net>\r\n  <b@example.net>\r\n"+
			"X-Folded: one\r\n\t  two\r\n"+
			"X-Late:\r\n first\r\n"+
			"X-Tail: end  \r\n", 1)
	s.fileRaw(id, raw)
	c := s.reader()
	c.do("GROUP "+carriedGroup, 211)
	for field, want := range map[string]string{
		"X-Folded":   "one   two",
		"X-Late":     "first",
		"X-Tail":     "end  ",
		"Subject":    " two  blanks    folded  ",
		"References": "<a@example.net>  <b@example.net>",
	} {
		expectLines(t, c.doBlock("HDR "+field+" 1", "225 Headers follow"), "1 "+want)
		expectLines(t, c.doBlock("XHDR "+field+" 1", "221 Headers follow"), "1 "+want)
	}
	// OVER gives what HDR gives.
	fields := c.overviewFields("1")
	for i, field := range []string{"Subject", "From", "Date", "Message-ID", "References"} {
		expectLines(t, c.doBlock("HDR "+field+" 1", "225 Headers follow"), "1 "+fields[i+1])
	}
}

// HDR's errors (RFC 3977 §8.5.2): 430, 412, 423 and 420, and 501 for bad
// arguments and 503 for a metadata item gonn does not have.
func TestReaderHDRErrors(t *testing.T) {
	c := hdrSite(t)
	for _, test := range []struct{ command, want string }{
		{"HDR Subject <unknown@example.net>", "430 No article with that Message-ID"},
		// A message-id of §9.8 that no article can have is unknown too.
		{"HDR Subject <x.y>", "430 No article with that Message-ID"},
		{"HDR Subject <x y>", "501 Invalid article range"},
		// An article only in a group the reader may not see is unknown.
		{"HDR Subject " + hdrHidden, "430 No article with that Message-ID"},
		{"HDR Subject 1-", "412 No newsgroup selected"},
		{"HDR Subject 1", "412 No newsgroup selected"},
		{"HDR Subject", "412 No newsgroup selected"},
		{"HDR", "501 Expected a field name"},
		{"HDR Sub:ject 1", "501 Expected a field name"},
		{"HDR Subject 0", "501 Invalid article range"},
		{"HDR Subject 1-x", "501 Invalid article range"},
		{"HDR Subject 1 2", "501 Invalid article range"},
		{"HDR :x-article-number " + hdrRich, "503 HDR not permitted on :x-article-number"},
		{"HDR : " + hdrRich, "503 HDR not permitted on :"},
	} {
		c.exchange(test.command, test.want)
	}
	c.do("GROUP "+emptyGroup, 211)
	c.exchange("HDR Subject", "420 Current article number is invalid")
	c.exchange("HDR Subject 1-", "423 No articles in that range")
	c.do("GROUP "+carriedGroup, 211)
	for _, numbers := range []string{"3", "3-", "2-1"} {
		c.exchange("HDR Subject "+numbers, "423 No articles in that range")
	}
}

// XHDR of RFC 2980 §2.6: 221, lines starting with the number or, by
// Message-ID, with the Message-ID, and no line for an article without the
// header.
func TestReaderXHDR(t *testing.T) {
	c := hdrSite(t)
	expectLines(t, c.doBlock("XHDR Subject "+hdrRich, "221 Headers follow"), hdrRich+" Fixture "+hdrRich)
	expectLines(t, c.doBlock("xhdr x-folded "+hdrRich, "221 Headers follow"), hdrRich+" one two")
	expectLines(t, c.doBlock("XHDR X-Missing "+hdrRich, "221 Headers follow"))
	c.do("GROUP "+carriedGroup, 211)
	expectLines(t, c.doBlock("XHDR Subject 1-", "221 Headers follow"), "1 Fixture "+hdrRich, "2 Fixture "+hdrPlain)
	expectLines(t, c.doBlock("XHDR X-Repeat 1-2", "221 Headers follow"), "1 first")
	expectLines(t, c.doBlock("XHDR X-Tab 1", "221 Headers follow"), "1 a b")
	expectLines(t, c.doBlock("XHDR X-Empty 1", "221 Headers follow"))
	expectLines(t, c.doBlock("XHDR :lines 2", "221 Headers follow"), "2 2")
	expectLines(t, c.doBlock("XHDR Subject", "221 Headers follow"), "1 Fixture "+hdrRich)
}

// XHDR's errors (RFC 2980 §2.6): 430, 412, and 420 for a range without
// articles as for an invalid current article.
func TestReaderXHDRErrors(t *testing.T) {
	c := hdrSite(t)
	for _, test := range []struct{ command, want string }{
		{"XHDR Subject <unknown@example.net>", "430 No article with that Message-ID"},
		{"XHDR Subject <x.y>", "430 No article with that Message-ID"},
		{"XHDR Subject x.y", "501 Invalid article range"},
		{"XHDR Subject " + hdrHidden, "430 No article with that Message-ID"},
		{"XHDR Subject 1-", "412 No newsgroup selected"},
		{"XHDR Subject", "412 No newsgroup selected"},
		{"XHDR", "501 Expected a field name"},
		{"XHDR Subject x", "501 Invalid article range"},
	} {
		c.exchange(test.command, test.want)
	}
	c.do("GROUP "+emptyGroup, 211)
	c.exchange("XHDR Subject", "420 Current article number is invalid")
	c.exchange("XHDR Subject 1-", "420 No articles in that range")
	c.do("GROUP "+carriedGroup, 211)
	for _, numbers := range []string{"3", "3-", "2-1"} {
		c.exchange("XHDR Subject "+numbers, "420 No articles in that range")
	}
}

// LIST HEADERS of RFC 3977 §8.6: any header, and the metadata items
// :bytes and :lines, the same for every argument.
func TestReaderLISTHEADERS(t *testing.T) {
	c := hdrSite(t)
	for _, command := range []string{"LIST HEADERS", "LIST HEADERS MSGID", "LIST HEADERS RANGE", "list headers range"} {
		expectLines(t, c.doBlock(command, "215 Fields follow"), ":", ":bytes", ":lines")
	}
	for _, command := range []string{"LIST HEADERS ALL", "LIST HEADERS MSGID RANGE"} {
		c.exchange(command, "501 Expected MSGID or RANGE")
	}
}
