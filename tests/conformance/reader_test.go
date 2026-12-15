//go:build conformance

package conformance

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The reader comparison of the review's comparison plan, item 4: the same
// reader session at INN's nnrpd and at gonn's reader, both logged in as
// compare, over articles both sites have. Each command is a row: same, or
// DIFF with the lines that differ after normalisation (normalise.go). A
// command gonn lacks shows as a difference, not as a failure.

// readerGroup holds the shared articles (sharedGroup). The smoke checks do
// not post to it.
const readerGroup = sharedGroup

// emptyGroup is carried by both sites and has no articles.
const emptyGroup = "local.admin"

// noSuchNumber is an article number neither site has in readerGroup.
const noSuchNumber = "999999999"

// readerStep is one command of the session. command may hold placeholders
// that each site fills in (see siteValues). post, if set, makes the step a
// POST of the article it returns for the site.
type readerStep struct {
	command string
	post    func(site string) []byte
}

func readerSteps() []readerStep {
	c := func(command string) readerStep { return readerStep{command: command} }
	return []readerStep{
		// RFC 3977 sections 5.2, 5.3, 7.1, 7.2. RFC 4643 section 2.2 says a
		// client does not send MODE READER after a login; the step shows what
		// each server does when one does.
		c("CAPABILITIES"),
		c("MODE READER"),
		c("HELP"),
		c("DATE"),
		// RFC 3977 section 7.6, RFC 6048, and the 501 for an unknown keyword
		// (section 7.6.1).
		c("LIST"),
		c("LIST ACTIVE"),
		c("LIST ACTIVE local.t*"),
		c("LIST ACTIVE.TIMES"),
		c("LIST NEWSGROUPS"),
		c("LIST NEWSGROUPS local.one"),
		c("LIST OVERVIEW.FMT"),
		c("LIST HEADERS"),
		c("LIST HEADERS MSGID"),
		c("LIST HEADERS RANGE"),
		c("LIST COUNTS"),
		c("LIST DISTRIB.PATS"),
		c("LIST DISTRIBUTIONS"),
		c("LIST MODERATORS"),
		c("LIST SUBSCRIPTIONS"),
		c("LIST MOTD"),
		c("LIST NOSUCHKEYWORD"),
		c("LIST ACTIVE local.* extra"),
		// RFC 3977 section 7.3.
		c("NEWGROUPS 20200101 000000 GMT"),
		c("NEWGROUPS 200101 000000 GMT"),
		c("NEWGROUPS 20991231 000000 GMT"),
		c("NEWGROUPS 2020 000000"),
		// No group selected: 412 (RFC 3977 sections 6.1.3, 6.2, 8.3, 8.5).
		c("ARTICLE"),
		c("HEAD 1"),
		c("BODY"),
		c("STAT"),
		c("NEXT"),
		c("LAST"),
		c("LISTGROUP"),
		c("OVER"),
		c("XOVER 1-2"),
		c("HDR Subject 1-2"),
		c("XHDR Subject 1-2"),
		// Unknown Message-ID: 430.
		c("ARTICLE {missing}"),
		c("HEAD {missing}"),
		c("BODY {missing}"),
		c("STAT {missing}"),
		c("OVER {missing}"),
		c("HDR Subject {missing}"),
		c("XHDR Subject {missing}"),
		// Unknown group, and GROUP without a name.
		c("GROUP local.nosuchgroup"),
		c("LISTGROUP local.nosuchgroup"),
		c("GROUP"),
		// An empty group: no current article, 420.
		c("GROUP " + emptyGroup),
		c("STAT"),
		c("ARTICLE"),
		c("NEXT"),
		c("LAST"),
		c("OVER"),
		c("HDR Subject"),
		// The shared articles by number (RFC 3977 sections 6.1, 6.2).
		c("GROUP " + readerGroup),
		c("LISTGROUP"),
		c("LISTGROUP " + readerGroup + " {n1}-{n3}"),
		c("LISTGROUP " + readerGroup + " {n2}-"),
		c("LISTGROUP " + readerGroup + " {n3}-{n1}"),
		c("LISTGROUP " + readerGroup + " {n1}"),
		c("LISTGROUP " + readerGroup + " x-y"),
		c("STAT {n1}"),
		c("ARTICLE"),
		c("ARTICLE {n1}"),
		c("HEAD {n2}"),
		c("BODY {n2}"),
		c("ARTICLE {n3}"),
		c("STAT {n2}"),
		c("NEXT"),
		c("LAST"),
		c("LAST"),
		c("STAT"),
		// By Message-ID: the current article does not change (section 6.2.1.2).
		c("ARTICLE {id2}"),
		c("HEAD {id3}"),
		c("BODY {id1}"),
		c("STAT {id3}"),
		c("STAT"),
		// Not in the group, and bad arguments.
		c("ARTICLE " + noSuchNumber),
		c("STAT " + noSuchNumber),
		c("ARTICLE abc"),
		c("STAT <no-angle-close"),
		// Overview (RFC 3977 section 8.3, RFC 2980 section 2.8).
		c("OVER {n1}-{n3}"),
		c("XOVER {n1}-{n3}"),
		c("OVER {n2}"),
		c("OVER {id2}"),
		c("OVER"),
		c("OVER {n3}-{n1}"),
		c("OVER " + noSuchNumber + "-"),
		c("XOVER " + noSuchNumber),
		c("OVER abc"),
		// Headers (RFC 3977 section 8.5, RFC 2980 section 2.6).
		c("HDR Subject {n1}-{n3}"),
		c("HDR subject {n1}-"),
		c("HDR Message-ID {id1}"),
		c("HDR References {n2}"),
		c("HDR Keywords {n1}-{n3}"),
		c("HDR :bytes {n1}"),
		c("HDR :lines {n1}-{n3}"),
		c("HDR Path {n1}"),
		c("HDR Subject"),
		c("HDR Subject {n3}-{n1}"),
		c("HDR Subject " + noSuchNumber),
		c("XHDR Subject {n1}-{n3}"),
		c("XHDR Subject {id2}"),
		c("XHDR Subject"),
		c("XHDR Subject " + noSuchNumber),
		// The ends of the group: 421 and 422, and the current article stays
		// (RFC 3977 sections 6.1.3 and 6.1.4).
		c("STAT {high}"),
		c("NEXT"),
		c("STAT"),
		c("STAT {low}"),
		c("LAST"),
		c("STAT"),
		// Unknown commands and arguments (RFC 3977 section 3.2.1).
		c("NOSUCHCOMMAND"),
		c("DATE extra"),
		c("MODE NOSUCHMODE"),
		c("CAPABILITIES NOSUCHKEYWORD"),
		// POST accepted and refused (RFC 3977 section 6.3.1, RFC 5537
		// section 3.5).
		{command: "POST (new article)", post: func(site string) []byte {
			_, article := testArticle(readerGroup, "reader-post-"+site)
			return article
		}},
		{command: "POST (duplicate Message-ID)", post: func(site string) []byte {
			return sharedArticles()[0].article
		}},
		{command: "POST (no Newsgroups)", post: func(site string) []byte {
			_, article := testArticle(readerGroup, "reader-post-nogroups-"+site)
			return []byte(strings.Replace(string(article), "Newsgroups: "+readerGroup+"\r\n", "", 1))
		}},
		{command: "POST (unknown group)", post: func(site string) []byte {
			_, article := testArticle("local.nosuchgroup", "reader-post-unknown-"+site)
			return article
		}},
		{command: "POST (bad Message-ID)", post: func(site string) []byte {
			id, article := testArticle(readerGroup, "reader-post-badid-"+site)
			return []byte(strings.Replace(string(article), id, "<no-at-sign."+runID+">", 1))
		}},
		{command: "POST (moderated group, no Approved)", post: func(site string) []byte {
			_, article := testArticle("local.moderated", "reader-post-moderated-"+site)
			return article
		}},
	}
}

// sharedArticle is one of the articles posted at INN that both sites
// carry when the session runs.
type sharedArticle struct {
	id      string
	article []byte
}

// sharedArticles returns the run's three shared articles: a plain one; one
// with References, a body line starting with a dot, and a line of only
// dots; and one with a folded Subject and a Keywords header.
func sharedArticles() []sharedArticle {
	id1, a1 := testArticle(readerGroup, "reader-1")
	id2, a2 := testArticle(readerGroup, "reader-2")
	a2 = []byte(strings.Replace(string(a2), "\r\n\r\n", "\r\nReferences: "+id1+"\r\n\r\n.dot line\r\n..\r\n", 1))
	id3, a3 := testArticle(readerGroup, "reader-3")
	a3 = []byte(strings.Replace(string(a3), "Subject: conformance reader-3\r\n",
		"Subject: conformance reader-3,\r\n folded\r\nKeywords: conformance\r\n", 1))
	return []sharedArticle{{id1, a1}, {id2, a2}, {id3, a3}}
}

// siteValues are the placeholders of the steps at one site.
type siteValues struct {
	name    string
	numbers numbering
	values  map[string]string
}

func (v siteValues) fill(command string) string {
	for key, value := range v.values {
		command = strings.ReplaceAll(command, "{"+key+"}", value)
	}
	return command
}

// findShared looks up the shared articles' numbers in readerGroup at one
// site, with LISTGROUP and STAT on its own session, and returns the
// placeholders. low and high are the group's.
func findShared(t *testing.T, name string, client *Client, shared []sharedArticle) siteValues {
	t.Helper()
	response, err := client.Command("LISTGROUP " + readerGroup)
	if err != nil || response.Code != 211 {
		t.Fatalf("%s: LISTGROUP %s: %v %v", name, readerGroup, response, err)
	}
	numbers, err := client.ReadLines()
	if err != nil {
		t.Fatalf("%s: LISTGROUP %s: %v", name, readerGroup, err)
	}
	fields := strings.Fields(response.Text)
	v := siteValues{name: name, numbers: numbering{}, values: map[string]string{
		"missing": messageID("reader-missing"),
		"low":     fields[1],
		"high":    fields[2],
	}}
	want := make(map[string]int)
	for i, article := range shared {
		want[article.id] = i + 1
		v.values[fmt.Sprintf("id%d", i+1)] = article.id
	}
	// The shared articles are among the last ones; look at no more than 50.
	for i := len(numbers) - 1; i >= 0 && i >= len(numbers)-50 && len(v.numbers) < len(shared); i-- {
		response, err := client.Command("STAT " + numbers[i])
		if err != nil {
			t.Fatalf("%s: STAT %s: %v", name, numbers[i], err)
		}
		f := strings.Fields(response.Text)
		if response.Code != 223 || len(f) < 2 || want[f[1]] == 0 {
			continue
		}
		n, _ := strconv.ParseInt(numbers[i], 10, 64)
		label := fmt.Sprintf("#%d", want[f[1]])
		v.numbers[n] = label
		v.values["n"+label[1:]] = numbers[i]
	}
	if len(v.numbers) != len(shared) {
		t.Fatalf("%s: found %d of the %d shared articles in %s", name, len(v.numbers), len(shared), readerGroup)
	}
	return v
}

// session is one site's logged-in reader session and its placeholders.
type session struct {
	client *Client
	values siteValues
	failed error // the connection error that ended the session
}

// run sends one step and returns the exchange. After a connection error
// every later step gets it too.
func (s *session) run(step readerStep) exchange {
	ex := exchange{command: s.values.fill(step.command)}
	switch {
	case s.failed != nil:
		ex.err = fmt.Errorf("session ended: %v", s.failed)
		return ex
	case step.post != nil:
		ex.status, ex.err = s.client.Command("POST")
		if ex.err == nil && ex.status.Code == 340 {
			var final Response
			final, ex.err = s.client.SendBlock(step.post(s.values.name))
			ex.final = &final
		}
	default:
		ex.status, ex.err = s.client.Command(ex.command)
		if ex.err == nil && multiLine(ex.command, ex.status.Code) {
			ex.data, ex.err = s.client.ReadLines()
			if ex.data == nil && ex.err == nil {
				ex.data = []string{}
			}
		}
	}
	s.failed = ex.err
	return ex
}

// TestReaderOutput posts the shared articles at INN, waits until innfeed
// has relayed them to gonn, and compares the reader session at both sites.
func TestReaderOutput(t *testing.T) {
	setup := requireSetup(t)
	t.Parallel()
	shared := sharedArticles()
	// One at a time: innfeed may use two connections, so articles sent
	// together can arrive, and be numbered, in another order.
	for i, article := range shared {
		response := post(t, setup.INNReader(t), article.article)
		check(t, fmt.Sprintf("reader: POST shared article %d to INN", i+1), response.Code == 240, response.String())
		if t.Failed() {
			return
		}
		response = waitStat(t, setup.GonnReader, article.id, 223, relayWait)
		check(t, fmt.Sprintf("reader: shared article %d relayed to gonn", i+1), response.Code == 223, response.String())
		if t.Failed() {
			return
		}
	}

	inn, gonn := setup.INNReader(t), setup.GonnReader(t)
	innValues := findShared(t, "inn", setup.INNReader(t), shared)
	gonnValues := findShared(t, "gonn", setup.GonnReader(t), shared)

	compareLines(t, "reader: greeting", []string{normaliseGreeting(inn.Greeting)}, []string{normaliseGreeting(gonn.Greeting)})
	// The sites run each step in turn, so that an article one site
	// relays after a POST step reaches the other after the same step.
	innSession, gonnSession := &session{client: inn, values: innValues}, &session{client: gonn, values: gonnValues}
	for i, step := range readerSteps() {
		innEx, gonnEx := innSession.run(step), gonnSession.run(step)
		now := time.Now()
		compareLines(t, fmt.Sprintf("reader %03d: %s", i+1, step.command),
			normalise(innEx, innValues.numbers, now), normalise(gonnEx, gonnValues.numbers, now))
	}
}

// compareLines records whether the two sites' normalised replies are the
// same.
func compareLines(t *testing.T, name string, inn, gonn []string) {
	t.Helper()
	result := resultSame
	if !slices.Equal(inn, gonn) {
		result = resultDiff
	}
	record(t, name, result, compareDetail(inn, gonn))
}
