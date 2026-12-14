//go:build conformance

package conformance

import (
	"slices"
	"strings"
	"testing"
	"time"
)

var testNow = time.Date(2026, 12, 14, 21, 45, 31, 0, time.UTC)

func normaliseLines(t *testing.T, command string, status string, data []string, numbers numbering) []string {
	t.Helper()
	response, err := parseResponse(status)
	if err != nil {
		t.Fatal(err)
	}
	return normalise(exchange{command: command, status: response, data: data}, numbers, testNow)
}

func wantLines(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("normalised to\n  %q\nwant\n  %q", got, want)
	}
}

// Rule: the text after the code of a status line is free (RFC 3977 section
// 3.2), so only the code is kept, unless the reply has arguments.
func TestNormaliseReplyTextAfterCode(t *testing.T) {
	wantLines(t, normaliseLines(t, "MODE READER", "200 server.home.koehntopp.de InterNetNews NNRP server ready", nil, nil), "200")
	wantLines(t, normaliseLines(t, "MODE READER", "200 Reader mode, posting permitted", nil, nil), "200")
	wantLines(t, normaliseLines(t, "LIST FOO", "501", nil, nil), "501")
}

// Rule: the greeting keeps only its code.
func TestNormaliseGreeting(t *testing.T) {
	if got := normaliseGreeting(Response{Code: 201, Text: "gonn reader ready"}); got != "201" {
		t.Errorf("greeting normalised to %q", got)
	}
}

// Rule: article numbers are site data. A number of a shared article becomes
// its label; any other becomes N; 0 (the Message-ID form) and leading
// zeros are read as numbers (RFC 3977 sections 6.2.1 and 6.1.1).
func TestNormaliseArticleNumbers(t *testing.T) {
	numbers := numbering{17: "#1", 18: "#2"}
	for _, tc := range []struct{ in, want string }{
		{"17", "#1"}, {"0000000018", "#2"}, {"0", "0"}, {"5", "N"}, {"abc", "abc"}, {"", ""},
	} {
		if got := numbers.number(tc.in); got != tc.want {
			t.Errorf("number(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	wantLines(t, normaliseLines(t, "STAT 17", "223 17 <a@b> status", nil, numbers), "223 #1 <a@b>")
	wantLines(t, normaliseLines(t, "STAT <a@b>", "223 0 <a@b> Article retrieved", nil, numbers), "223 0 <a@b>")
	wantLines(t, normaliseLines(t, "NEXT", "223 19 <c@d> Article retrieved; request text separately", nil, numbers), "223 N <c@d>")
	// GROUP: the count is N unless 0; low and high are article numbers.
	wantLines(t, normaliseLines(t, "GROUP local.test", "211 2 17 18 local.test", nil, numbers), "211 N #1 #2 local.test")
	wantLines(t, normaliseLines(t, "GROUP local.admin", "211 0 1 0 local.admin", nil, numbers), "211 0 N 0 local.admin")
	wantLines(t, normaliseLines(t, "LISTGROUP local.test", "211 3 5 18 local.test list follows", []string{"5", "17", "18"}, numbers),
		"211 N N #2 local.test", "N", "#1", "#2")
	wantLines(t, normaliseLines(t, "LIST ACTIVE", "215 list", []string{"local.one 0000000037 0000000001 y"}, numbers), "215", "local.one N N y")
	wantLines(t, normaliseLines(t, "LIST COUNTS", "215 list", []string{"local.one 37 1 37 y", "local.admin 0 1 0 y"}, numbers),
		"215", "local.admin 0 N 0 y", "local.one N N N y")
	wantLines(t, normaliseLines(t, "NEWGROUPS 20200101 000000 GMT", "231 list", []string{"local.one 37 1 y"}, numbers), "231", "local.one N N y")
}

// The labels belong to the shared group: the same numbers in another group
// are other articles.
func TestNormaliseArticleNumbersOnlyInSharedGroup(t *testing.T) {
	numbers := numbering{1: "#1", 2: "#2"}
	wantLines(t, normaliseLines(t, "LIST", "215 list", []string{"local.test 2 1 y", "local.one 2 1 y"}, numbers),
		"215", "local.one N N y", "local.test #2 #1 y")
	wantLines(t, normaliseLines(t, "GROUP local.admin", "211 0 1 0 local.admin", nil, numbers), "211 0 N 0 local.admin")
	wantLines(t, normaliseLines(t, "LIST COUNTS", "215 list", []string{"local.moderated 2 1 2 m"}, numbers), "215", "local.moderated N N N m")
}

// Rule: Xref is site data (RFC 5536 section 3.2.14). It is dropped from
// article headers, folded or not, from overview lines, and from HDR values.
func TestNormaliseXref(t *testing.T) {
	head := []string{"Path: not-for-mail", "Xref: server.home.koehntopp.de", " local.test:17", "Subject: x"}
	wantLines(t, normaliseLines(t, "HEAD 17", "221 17 <a@b>", head, numbering{17: "#1"}), "221 #1 <a@b>", "Path: not-for-mail", "Subject: x")
	over := []string{"17\tsubject\tfrom\tdate\t<a@b>\t\t123\t4\tXref: server local.test:17"}
	wantLines(t, normaliseLines(t, "OVER 17", "224 overview", over, numbering{17: "#1"}), "224", "#1\tsubject\tfrom\tdate\t<a@b>\t\tN\t4")
	wantLines(t, normaliseLines(t, "HDR Xref 17", "225 follows", []string{"17 server local.test:17"}, numbering{17: "#1"}), "225", "#1 XREF")
}

// Rule: the head of Path names the sites the article passed (RFC 5537
// section 3.2.1). Leading site identities and diagnostics are dropped, in
// articles and HDR values.
func TestNormalisePathHeads(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"server.home.koehntopp.de!.POSTED.kk-monitor.home.koehntopp.de!not-for-mail", "not-for-mail"},
		{"gonn-conformance.test!!server.home.koehntopp.de!.POSTED!not-for-mail", "not-for-mail"},
		{"gonn-conformance.test!.MISMATCH.x!server.home.koehntopp.de!other.site!not-for-mail", "other.site!not-for-mail"},
		{"not-for-mail", "not-for-mail"},
		{" server.home.koehntopp.de!a ", "a"},
	} {
		if got := normalisePath(tc.in); got != tc.want {
			t.Errorf("normalisePath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	article := []string{"Path: server.home.koehntopp.de!.POSTED.host!", " not-for-mail", "Subject: x", "", "Path: in the body"}
	wantLines(t, normaliseLines(t, "ARTICLE 17", "220 17 <a@b>", article, numbering{17: "#1"}),
		"220 #1 <a@b>", "Path: not-for-mail", "Subject: x", "", "Path: in the body")
	wantLines(t, normaliseLines(t, "XHDR Path 17", "221 follows", []string{"17 gonn-conformance.test!!x"}, numbering{17: "#1"}), "221", "#1 x")
}

// Rule: the order of LIST output is not specified (RFC 3977 section 7.6),
// so the lines are sorted. LIST OVERVIEW.FMT keeps its order, which is
// the order of the overview fields (section 8.4).
func TestNormaliseListOrder(t *testing.T) {
	wantLines(t, normaliseLines(t, "LIST NEWSGROUPS", "215 descriptions", []string{"local.two\tTwo", "local.one\tOne"}, nil),
		"215", "local.one\tOne", "local.two\tTwo")
	wantLines(t, normaliseLines(t, "LIST OVERVIEW.FMT", "215 order", []string{"Subject:", "From:"}, nil), "215", "Subject:", "From:")
	wantLines(t, normaliseLines(t, "LIST", "215 list", []string{"local.two 1 1 y", "local.one 1 1 y"}, nil),
		"215", "local.one N N y", "local.two N N y")
}

// Rule: CAPABILITIES drops IMPLEMENTATION (RFC 3977 section 5.2.2: it is
// informative), and sorts the lines and each line's arguments, but VERSION
// stays first, where it must be.
func TestNormaliseCapabilities(t *testing.T) {
	data := []string{"VERSION 2", "IMPLEMENTATION INN 2.8.0", "READER", "LIST NEWSGROUPS ACTIVE", "HDR"}
	wantLines(t, normaliseLines(t, "CAPABILITIES", "101 Capability list:", data, nil),
		"101", "VERSION 2", "HDR", "LIST ACTIVE NEWSGROUPS", "READER")
}

// Rule: DATE's value is the server's clock (RFC 3977 section 7.1). A valid
// value within ten minutes of the harness's clock becomes a placeholder.
func TestNormaliseDate(t *testing.T) {
	wantLines(t, normaliseLines(t, "DATE", "111 20261214214731", nil, nil), "111 yyyymmddhhmmss")
	wantLines(t, normaliseLines(t, "DATE", "111 20261214221000", nil, nil), "111 20261214221000 (not within 10 minutes)")
	wantLines(t, normaliseLines(t, "DATE", "111 2026121421", nil, nil), "111 2026121421 (not yyyymmddhhmmss)")
}

// Rule: HELP's text is free (RFC 3977 section 7.2); only the set of command
// names it lists is compared.
func TestNormaliseHelp(t *testing.T) {
	data := []string{"  ARTICLE [message-ID|number]", "  MODE READER", "HEAD", "Report problems to <usenet@x>.", "  date"}
	wantLines(t, normaliseLines(t, "HELP", "100 Legal commands", data, nil), "100", "ARTICLE", "HEAD", "MODE")
}

// Rule: LIST ACTIVE.TIMES holds each site's creation time and creator
// (RFC 3977 section 7.6.4); only their form is kept.
func TestNormaliseActiveTimes(t *testing.T) {
	data := []string{"local.one 1797278976 kris@server.local", "local.admin 1797278976 gonn", "bad line"}
	wantLines(t, normaliseLines(t, "LIST ACTIVE.TIMES", "215 times", data, nil),
		"215", "bad line", "local.admin TIME CREATOR", "local.one TIME CREATOR")
}

// Rule: the size of an article (overview :bytes, HDR :bytes) differs with
// its Path and Xref, so it becomes N.
func TestNormaliseBytes(t *testing.T) {
	wantLines(t, normaliseLines(t, "HDR :bytes 17", "225 follows", []string{"17 812"}, numbering{17: "#1"}), "225", "#1 N")
	wantLines(t, normaliseLines(t, "XOVER 17", "224 follows", []string{"17\ts\tf\td\t<a@b>\t\t812\t3"}, numbering{17: "#1"}),
		"224", "#1\ts\tf\td\t<a@b>\t\tN\t3")
}

// POST keeps the codes of both replies.
func TestNormalisePost(t *testing.T) {
	got := normalise(exchange{command: "POST", status: Response{Code: 340, Text: "Ok"}, final: &Response{Code: 441, Text: "435 Duplicate"}}, nil, testNow)
	wantLines(t, got, "340 441")
	got = normalise(exchange{command: "POST", status: Response{Code: 440, Text: "Posting not permitted"}}, nil, testNow)
	wantLines(t, got, "440")
}

// A connection error is part of the transcript.
func TestNormaliseError(t *testing.T) {
	got := normalise(exchange{command: "DATE", err: errTest}, nil, testNow)
	wantLines(t, got, "no reply: test error")
}

var errTest = testError("test error")

type testError string

func (e testError) Error() string { return string(e) }

func TestMultiLine(t *testing.T) {
	for _, tc := range []struct {
		command string
		code    int
		want    bool
	}{
		{"LISTGROUP local.test", 211, true}, {"GROUP local.test", 211, false}, {"HELP", 100, true},
		{"CAPABILITIES", 101, true}, {"LIST", 215, true}, {"ARTICLE 1", 220, true}, {"HEAD 1", 221, true},
		{"XHDR Subject 1", 221, true}, {"BODY 1", 222, true}, {"STAT 1", 223, false}, {"OVER", 224, true},
		{"HDR Subject", 225, true}, {"NEWGROUPS 20200101 000000", 231, true}, {"DATE", 111, false}, {"LIST", 501, false},
	} {
		if got := multiLine(tc.command, tc.code); got != tc.want {
			t.Errorf("multiLine(%q, %d) = %v", tc.command, tc.code, got)
		}
	}
}

func TestDiffLines(t *testing.T) {
	for _, tc := range []struct {
		name      string
		inn, gonn []string
		want      []string
	}{
		{"same", []string{"215", "a"}, []string{"215", "a"}, nil},
		{"code", []string{"100"}, []string{"500"}, []string{"-100", "+500"}},
		{"missing line", []string{"215", "a", "b", "c"}, []string{"215", "a", "c"}, []string{"-b"}},
		{"extra line", []string{"215", "a"}, []string{"215", "a", "z"}, []string{"+z"}},
		{"changed line", []string{"215", "a m", "b"}, []string{"215", "a n", "b"}, []string{"-a m", "+a n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := diffLines(tc.inn, tc.gonn); !slices.Equal(got, tc.want) {
				t.Errorf("diffLines = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCompareDetail(t *testing.T) {
	if got := compareDetail([]string{"200"}, []string{"201"}); got != "INN 200, gonn 201" {
		t.Errorf("single lines: %q", got)
	}
	if got := compareDetail([]string{"215", "a"}, []string{"215", "a"}); got != "215, 1 line" {
		t.Errorf("same block: %q", got)
	}
	if got := compareDetail([]string{"111 x"}, []string{"111 x"}); got != "111 x" {
		t.Errorf("same line: %q", got)
	}
	got := compareDetail([]string{"215", "a", "b"}, []string{"215", "a"})
	if got != "INN 215, 2 lines; gonn 215, 1 line; -INN +gonn: -b" {
		t.Errorf("block: %q", got)
	}
	long := compareDetail([]string{"215", strings.Repeat("x", 2000)}, []string{"215"})
	if len(long) > maxDetail+3 || !strings.HasSuffix(long, "...") {
		t.Errorf("long detail not cut: %d bytes", len(long))
	}
}
