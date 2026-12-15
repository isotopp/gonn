//go:build conformance

package conformance

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// hdrArticle is posted to INN and relayed to gonn, so both sites hold the
// same article. Its headers cover the cases of RFC 3977 section 8.5.2: a
// repeated header, a folded one, a TAB inside a value, and an overview
// header and a header outside the overview.
func hdrArticle(group, tag string) (id string, article []byte) {
	id = messageID(tag)
	return id, []byte("Path: not-for-mail\r\n" +
		"From: Harness <harness@conformance.test>\r\n" +
		"Newsgroups: " + group + "\r\n" +
		"Subject: conformance " + tag + "\r\n" +
		"Message-ID: " + id + "\r\n" +
		"Date: " + time.Now().UTC().Format("Mon, 02 Jan 2006 15:04:05 -0700") + "\r\n" +
		"X-Repeat: first\r\n" +
		"X-Folded: one\r\n\ttwo\r\n" +
		"X-Tab: a\tb\r\n" +
		"X-Repeat: second\r\n" +
		"Organization: Conformance\r\n" +
		"\r\n" +
		"Line one.\r\nLine two.\r\n")
}

// hdrFields are the fields the HDR and XHDR checks ask for.
var hdrFields = []string{"Subject", "subject", "Message-ID", "X-Repeat", "x-folded", "X-Tab", "Organization", "X-Missing", ":lines"}

// readerReply sends one command and returns its status line and, for a
// multi-line reply, its lines.
func readerReply(t *testing.T, client *Client, command string) (Response, []string) {
	t.Helper()
	response, err := client.Command(command)
	if err != nil {
		t.Fatalf("%s: %v", command, err)
	}
	if response.Code != 215 && response.Code != 221 && response.Code != 225 {
		return response, nil
	}
	lines, err := client.ReadLines()
	if err != nil {
		t.Fatalf("%s: %v", command, err)
	}
	return response, lines
}

// articleNumber selects group and returns the article's number in it,
// from the overview: STAT by Message-ID answers 0 at both sites.
func articleNumber(t *testing.T, client *Client, group, id string) string {
	t.Helper()
	if response, _ := readerReply(t, client, "GROUP "+group); response.Code != 211 {
		t.Fatalf("GROUP %s: %s", group, response)
	}
	response, err := client.Command("XOVER 1-")
	if err != nil || response.Code != 224 {
		t.Fatalf("XOVER 1-: %s %v", response, err)
	}
	lines, err := client.ReadLines()
	if err != nil {
		t.Fatalf("XOVER 1-: %v", err)
	}
	for _, line := range lines {
		if fields := strings.Split(line, "\t"); len(fields) > 4 && fields[4] == id {
			return fields[0]
		}
	}
	t.Fatalf("%s not in the overview of %s", id, group)
	return ""
}

// withoutNumber drops the leading article number of each line of a range
// reply, since the sites number their articles differently.
func withoutNumber(lines []string) []string {
	result := make([]string, len(lines))
	for i, line := range lines {
		_, rest, _ := strings.Cut(line, " ")
		result[i] = rest
	}
	return result
}

// HDR, XHDR and LIST HEADERS answer the same at both sites on the same
// article (RFC 3977 sections 8.5 and 8.6, RFC 2980 section 2.6), apart
// from article numbers, and :bytes, which counts each site's own Path
// and Xref. Where gonn differs on purpose, the check is that gonn gives
// its own answer, with INN's in the detail:
//
//   - INN has :bytes and :lines only from its overview, so not by
//     Message-ID (HDR 503, XHDR no line, LIST HEADERS and LIST HEADERS
//     MSGID without them). gonn computes them for every form.
//   - XHDR with a range without articles: gonn answers 420, as RFC 2980
//     section 2.6 says; INN answers 221 with no lines.
func TestReaderHDR(t *testing.T) {
	setup := requireSetup(t)
	t.Parallel()
	const group = "local.two"
	id, article := hdrArticle(group, "hdr")
	response := post(t, setup.INNReader(t), article)
	check(t, "hdr: POST to INN", response.Code == 240, response.String())
	if response.Code != 240 {
		return
	}
	response = waitStat(t, setup.GonnReader, id, 223, relayWait)
	check(t, "hdr: INN relays to gonn", response.Code == 223, response.String())
	if response.Code != 223 {
		return
	}

	compare := func(name, gonnCommand, innCommand string, gonn, inn *Client, normalise func([]string) []string) {
		t.Helper()
		gonnResponse, gonnLines := readerReply(t, gonn, gonnCommand)
		innResponse, innLines := readerReply(t, inn, innCommand)
		gonnLines, innLines = normalise(gonnLines), normalise(innLines)
		same := gonnResponse.Code == innResponse.Code && slices.Equal(gonnLines, innLines)
		check(t, "hdr: "+name, same, fmt.Sprintf("gonn %d %q, INN %d %q", gonnResponse.Code, gonnLines, innResponse.Code, innLines))
	}
	// differs checks a known difference: gonn's reply must be want.
	differs := func(name, line, reason string, gonn, inn *Client, wantCode int, want ...string) {
		t.Helper()
		gonnResponse, gonnLines := readerReply(t, gonn, line)
		innResponse, innLines := readerReply(t, inn, line)
		same := gonnResponse.Code == wantCode && slices.Equal(gonnLines, want)
		check(t, "hdr: "+name+" (differs: "+reason+")", same, fmt.Sprintf("gonn %d %q, INN %d %q", gonnResponse.Code, gonnLines, innResponse.Code, innLines))
	}
	asIs := func(lines []string) []string { return lines }
	sorted := func(lines []string) []string { return slices.Sorted(slices.Values(lines)) }
	numberOnly := func(lines []string) []string {
		result := slices.Clone(lines)
		for i, line := range result {
			first, _, _ := strings.Cut(line, " ")
			result[i] = first
		}
		return result
	}

	// Before any group is selected.
	gonn, inn := setup.GonnReader(t), setup.INNReader(t)
	for _, field := range hdrFields {
		if field == ":lines" {
			continue
		}
		for _, command := range []string{"HDR", "XHDR"} {
			line := command + " " + field + " " + id
			compare(line, line, line, gonn, inn, asIs)
		}
	}
	const byID = "INN has metadata only from its overview"
	differs("HDR :lines <id>", "HDR :lines "+id, byID, gonn, inn, 225, "0 2")
	differs("XHDR :lines <id>", "XHDR :lines "+id, byID, gonn, inn, 221, id+" 2")
	for _, command := range []string{"HDR :bytes", "XHDR :bytes"} {
		gonnResponse, gonnLines := readerReply(t, gonn, command+" "+id)
		innResponse, innLines := readerReply(t, inn, command+" "+id)
		check(t, "hdr: "+command+" <id> (differs: "+byID+")", len(numberOnly(gonnLines)) == 1 && gonnResponse.Code/100 == 2,
			fmt.Sprintf("gonn %d %q, INN %d %q", gonnResponse.Code, gonnLines, innResponse.Code, innLines))
	}
	for _, line := range []string{
		"HDR Subject " + messageID("hdr-unknown"),
		"XHDR Subject " + messageID("hdr-unknown"),
		"HDR Subject 1-",
		"HDR Subject",
		"XHDR Subject 1-",
		"XHDR Subject",
		"HDR",
		"XHDR",
	} {
		compare(line, line, line, gonn, inn, asIs)
	}
	compare("LIST HEADERS RANGE", "LIST HEADERS RANGE", "LIST HEADERS RANGE", gonn, inn, sorted)
	for _, line := range []string{"LIST HEADERS", "LIST HEADERS MSGID"} {
		differs(line, line, byID, gonn, inn, 215, ":", ":bytes", ":lines")
	}

	// In the group, by number, by range and for the current article.
	gonnNumber := articleNumber(t, gonn, group, id)
	innNumber := articleNumber(t, inn, group, id)
	for _, field := range hdrFields {
		for _, command := range []string{"HDR", "XHDR"} {
			compare(command+" "+field+" n", command+" "+field+" "+gonnNumber, command+" "+field+" "+innNumber, gonn, inn, withoutNumber)
			compare(command+" "+field+" n-n", command+" "+field+" "+gonnNumber+"-"+gonnNumber, command+" "+field+" "+innNumber+"-"+innNumber, gonn, inn, withoutNumber)
		}
	}
	readerReply(t, gonn, "STAT "+gonnNumber)
	readerReply(t, inn, "STAT "+innNumber)
	for _, line := range []string{"HDR X-Repeat", "XHDR X-Repeat"} {
		compare(line+" (current article)", line, line, gonn, inn, withoutNumber)
	}
	for _, numbers := range []string{"5-3", "999999999", "999999999-"} {
		line := "HDR Subject " + numbers
		compare(line, line, line, gonn, inn, asIs)
		line = "XHDR Subject " + numbers
		differs(line, line, "RFC 2980 section 2.6 answers 420", gonn, inn, 420)
	}
}
