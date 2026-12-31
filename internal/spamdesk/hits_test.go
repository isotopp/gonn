package spamdesk

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"gonn/internal/metadata"
	"gonn/internal/spamfilter"
	"gonn/internal/spamhits"
)

func webHit(id int64, at time.Time, check, key string) spamhits.Hit {
	return spamhits.Hit{SpamHit: metadata.SpamHit{ID: id, At: at, MessageID: fmt.Sprintf("<%d@x.example>", id), Check: check, Key: key, Count: 6, Limit: 5, Action: "report", Result: "accepted", Peer: "upstream"}}
}

// 10,000 hits, 50 floods of 100 among 5,000 single ones: the pages have each hit once,
// also while others come.
func TestPagesOfTenThousandHits(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	var hits []spamhits.Hit // The latest first.
	for id := int64(10_000); id > 0; id-- {
		key := fmt.Sprint("single", id)
		if id%2 == 0 {
			key = fmt.Sprint("flood", id%100)
		}
		hits = append(hits, webHit(id, at.Add(time.Duration(id)*time.Second), "body", key))
	}
	seen, pages, rowsSeen := map[int64]int{}, 0, 0
	var question Question
	var next int64
	for {
		page, rows := pageOfHits(hits, question, next)
		if page.Found != 10_000 || page.Total != 5_050 || page.Before != rowsSeen || page.Until != 10_000 || len(rows) > hitRowsPerPage {
			t.Fatalf("page %d: %+v with %d rows", pages, page, len(rows))
		}
		pages, rowsSeen = pages+1, rowsSeen+len(rows)
		for _, row := range rows {
			for _, hit := range row {
				seen[hit.ID]++
			}
		}
		if page.Next == 0 {
			break
		}
		question.Until, next = page.Until, page.Next
		// A new hit in a flood that was not shown yet, and one of its own.
		newest := hits[0].ID
		hits = append([]spamhits.Hit{webHit(newest+2, at.Add(20_000*time.Second), "body", "flood98"), webHit(newest+1, at.Add(20_000*time.Second), "body", "new")}, hits...)
	}
	if pages != 101 || len(seen) != 10_000 {
		t.Errorf("%d pages with %d hits", pages, len(seen))
	}
	for id, times := range seen {
		if times != 1 || id > 10_000 {
			t.Fatalf("hit %d came %d times", id, times)
		}
	}
	if page, rows := pageOfHits(hits, Question{Until: 10_000}, 1_000_000); page.Before != 0 || len(rows) != 50 {
		t.Errorf("a place that is not there: %+v", page)
	}
	if page, rows := pageOfHits(hits[len(hits)-1:], Question{Until: 10_000}, 0); page.Total != 1 || len(rows) != 1 {
		t.Errorf("one hit: %+v", page)
	}
}

func TestFiltersOfHits(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	rule := webHit(3, at, "rule", "")
	rule.Rule, rule.Action, rule.Result = "a=b", "drop", "dropped"
	post := webHit(2, at, "body", "k")
	post.Peer, post.Account = "", "alice"
	hits := []spamhits.Hit{rule, post, webHit(1, at, "crosspost", "")}
	for _, c := range []struct {
		question Question
		want     string // The IDs.
	}{
		{Question{}, "3 2 1"},
		{Question{Check: "rule"}, "3"},
		{Question{Rule: "a=b"}, "3"},
		{Question{Peer: "upstream"}, "3 1"},
		{Question{Peer: "upstream", Action: "report"}, "1"},
		{Question{Account: "alice"}, "2"},
		{Question{Account: "limit=5"}, ""},
		{Question{Until: 2}, "2 1"},
	} {
		page, rows := pageOfHits(hits, c.question, 0)
		var ids []string
		for _, row := range rows {
			ids = append(ids, fmt.Sprint(row[0].ID))
		}
		if got := strings.Join(ids, " "); got != c.want {
			t.Errorf("%+v: %s; want %s", c.question, got, c.want)
		}
		want := hitChoices{[]string{"crosspost", "binary", "body", "sender", "host"}, []string{"a=b"}, []string{"upstream"}, []string{"alice"}}
		if !reflect.DeepEqual(page.Choices, want) {
			t.Errorf("%+v: the choices are %+v", c.question, page.Choices)
		}
	}
}

// hostileArticle has all that a stranger can try on whoever reads it.
var hostileArticle = strings.ReplaceAll(`Path: news.example.net!!upstream!not-for-mail
From: =?UTF-8?Q?=E2=80=AEgro.elpmaxe=40nimda=3Cscript=3E?= <evil@example.net>
Newsgroups: local.test,local.<img src=x onerror=boom()>
Subject: <img src=x onerror=boom()>
	=?UTF-8?Q?=E2=81=A6_and=0D=0AX-Injected:_yes?=
Message-ID: <evil@example.net>
X-Raw: `+"\x1b]0;title\x07\u200B"+`
Date: Wed, 30 Dec 2026 12:00:00 +0000
MIME-Version: 1.0
Content-Type: multipart/mixed; boundary=b

--b
Content-Type: text/html; charset=utf-8

<html><head><script>boom()</script><style>body{background:url(http://track.example/s)}</style><meta http-equiv=refresh content="0;url=http://track.example/r"></head>
<body onload="boom()">Buy <a href="http://casino.example/?a=1&amp;b=2">at your bank</a> <a href="javascript:boom()">or here</a>
<img src="http://track.example/pixel.gif?id=7" width=1 height=1><iframe src="http://track.example/f"></iframe>&lt;script&gt;boom()&lt;/script&gt; &#x202E;gpj.exe&#x202C;</body></html>
--b
Content-Type: text/plain; charset=utf-8

`+"plain \x1b[2J\u202Eevil\u202C \u2066x\u2069\x00\n> quoted\n"+`
--b
Content-Type: application/x-msdownload; name="=?UTF-8?Q?=E2=80=AEgpj.exe?="
Content-Disposition: attachment; filename="../../`+"\u202E"+`gpj.<b>exe"
Content-Transfer-Encoding: base64

TVqQAAMAAAAEAAAA
--b
Content-Type: message/rfc822

From: inner@example.net
Subject: inside

inner text
--b
Content-Type: image/svg+xml; name=x.svg

<svg xmlns="http://www.w3.org/2000/svg" onload="boom()"/>
--b--
`, "\n", "\r\n")

// invisible reports whether a text has something with an effect that nobody sees.
func invisible(text string) bool {
	return strings.ContainsFunc(text, func(r rune) bool {
		return r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == '\u200B')
	})
}

func TestAHostileArticleIsText(t *testing.T) {
	t.Parallel()
	content := viewContent([]byte(hostileArticle))
	answer, err := json.Marshal(content)
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(string(answer), "<>&") {
		t.Errorf("the JSON has characters of markup: %s", answer)
	}
	if invisible(content.Text) || content.TextCut || content.HeadersCut {
		t.Errorf("the text is %q, %v", content.Text, content.TextCut)
	}
	for _, want := range []string{"casino.example/?a=1&b=2", "<script>boom()</script>", "[U+202E]gpj.exe[U+202C]", "[U+202E]evil[U+202C] [U+2066]x[U+2069]", "\n> quoted", "Subject: inside\n", "inner text"} {
		if !strings.Contains(content.Text, want) {
			t.Errorf("the text lacks %q:\n%s", want, content.Text)
		}
	}
	for _, not := range []string{"javascript:", "track.example", "onload", "TVqQ", "<svg"} {
		if strings.Contains(content.Text, not) {
			t.Errorf("the text has %q:\n%s", not, content.Text)
		}
	}
	headers := map[string]string{}
	for _, header := range content.Headers {
		if invisible(header.Name+header.Value) || strings.Contains(header.Value, "\n") {
			t.Errorf("the header %q", header)
		}
		headers[header.Name] = header.Value
	}
	if len(headers) != 9 || !strings.HasPrefix(headers["Subject"], "<img src=x onerror=boom()>") || !strings.Contains(headers["From"], "[U+202E]") {
		t.Errorf("the headers are %q", content.Headers)
	}
	if len(content.Attachments) != 2 || !strings.HasSuffix(content.Attachments[0].Name, "[U+202E]gpj.<b>exe") || strings.Contains(content.Attachments[0].Name, "/") || content.Attachments[0].Size != 12 {
		t.Errorf("the attachments are %+v", content.Attachments)
	}
	var listed viewedHit
	listed.describe(readLine([]byte(hostileArticle)))
	if invisible(*listed.Sender+*listed.Subject+strings.Join(listed.Groups, "")) || listed.GroupCount != 2 || !strings.Contains(*listed.Sender, "[U+202E]") {
		t.Errorf("the list has %+v", listed)
	}
}

// What is long is cut between two characters, and says so.
func TestALongArticleIsCut(t *testing.T) {
	t.Parallel()
	article := func(body string) []byte {
		return []byte("From: a@example.net\r\nSubject: " + strings.Repeat("é", 700) + "\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + body)
	}
	for name, c := range map[string]struct {
		body string
		size int
		cut  bool
	}{
		"just fits":          {strings.Repeat("a", maxViewedText), maxViewedText, false},
		"one more":           {strings.Repeat("a", maxViewedText+1), maxViewedText, true},
		"half a character":   {"a" + strings.Repeat("語", maxViewedText/3+1), maxViewedText - maxViewedText%3 + 1, true},
		"hidden ones":        {strings.Repeat("\u202E", 100_000), maxViewedText / 8 * 8, true},
		"more than is read":  {strings.Repeat("a\r\n", 1<<20), maxViewedText, true},
		"a large attachment": {"", 0, false},
	} {
		raw := article(c.body)
		if name == "a large attachment" {
			raw = []byte("MIME-Version: 1.0\r\nContent-Type: application/zip; name=a.zip\r\nContent-Transfer-Encoding: base64\r\n\r\n" + base64.StdEncoding.EncodeToString(make([]byte, 3<<20)))
		}
		content := viewContent(raw)
		if len(content.Text) > maxViewedText || len(content.Text) < c.size-2 || content.TextCut != c.cut || !utf8.ValidString(content.Text) || strings.HasSuffix(strings.TrimSuffix(content.Text, "]"), "[U+202") {
			t.Errorf("%s: %d bytes, cut: %v", name, len(content.Text), content.TextCut)
		}
	}
	header := viewContent([]byte("From: a@example.net\r\nX-Long: " + strings.Repeat("\u202E", 30_000) + "\r\nX-Last: a\r\n\r\ntext"))
	if !header.HeadersCut || len(header.Headers) != 2 || header.Text != "text" {
		t.Errorf("a long header: %d fields, %v, %q", len(header.Headers), header.HeadersCut, header.Text)
	}
	var listed viewedHit
	listed.describe(readLine(article("")))
	if subject := *listed.Subject; len(subject) > maxHitSubject+3 || !strings.HasSuffix(subject, "é…") {
		t.Errorf("the subject in the list is %q", subject)
	}
}

// The answers for the tests of the app.
func TestTheExamplesOfSpamHits(t *testing.T) {
	t.Parallel()
	at := func(hour, minute, second int) time.Time {
		return time.Date(2026, 12, 30, hour, minute, second, 0, time.UTC)
	}
	text := func(text string) *string { return &text }
	hit := func(id int64, at time.Time, about string, check, rule string, count, limit int, action, result string) viewedHit {
		viewed := viewedHit{ID: id, spamHit: spamHit{Time: at, MessageID: "<" + about + ">", foundHit: foundHit{Check: check, Rule: rule, Count: count, Limit: limit, Action: action}, Result: result, Peer: "upstream.example"}}
		return viewed
	}
	flood := []viewedHit{
		hit(812, at(14, 5, 12), "c9@example.net", "body", "", 9, 5, "drop", "dropped"),
		hit(808, at(14, 4, 0), "c8@example.net", "body", "", 8, 5, "report", "accepted"),
		hit(805, at(14, 3, 0), "c7@example.net", "body", "", 7, 5, "report", "accepted"),
	}
	flood[1].Peer = "both.example"
	for i := range flood {
		flood[i].Sender, flood[i].Subject, flood[i].Groups, flood[i].GroupCount = text(fmt.Sprintf("Joe <joe%d@example.net>", 9-i)), text([]string{"Win today", "A tip for you", "Easy money"}[i]), []string{"comp.misc"}, 1
	}
	hostile := hit(810, at(14, 4, 30), "evil/'$x@example.net", "crosspost", "", 16, 14, "report", "accepted")
	hostile.describe(readLine([]byte(hostileArticle)))
	hostile.GroupCount = 16
	ruled := hit(809, at(14, 4, 10), "note1@example.org", "rule", "casino", 0, 0, "drop", "dropped")
	ruled.Sender, ruled.Subject, ruled.Groups, ruled.GroupCount = text("Ann <ann@example.org>"), text("Warning: a new casino flood"), []string{"misc.test"}, 1
	refused := hit(807, at(14, 3, 30), "sswil23@news.example.net", "body", "", 6, 5, "drop", "refused")
	refused.Peer, refused.Account = "", "alice"
	broken := hit(806, at(14, 3, 10), "broken@example.net", "binary", "", 0, 0, "report", "accepted")
	broken.Unreadable = true
	single := func(hit viewedHit) hitRow {
		row := hitRow{viewedHit: hit, Hits: 1, First: hit.Time, Sources: 1}
		if hit.Result != "accepted" {
			row.Dropped = 1
		}
		return row
	}
	page := HitPage{
		Rows:  []hitRow{{viewedHit: flood[0], Hits: 3, First: at(14, 3, 0), Dropped: 1, Sources: 2, Earlier: 40}, single(hostile), single(ruled), single(refused), single(broken)},
		Found: 120, Total: 61, Until: 812, Next: 700,
		Choices: hitChoices{Checks(), []string{"casino", "old"}, []string{"both.example", "upstream.example"}, []string{"alice"}},
	}
	checkWebExample(t, "spam-hits.json", page)
	page.Rows[0].Opened = flood
	checkWebExample(t, "spam-hits-open.json", page)

	checkWebExample(t, "spam-article.json", ViewedArticle{
		MessageID: "<evil/'$x@example.net>", Fate: "accepted, and is in local.test", Hits: []spamHit{hostile.spamHit, hit(811, at(14, 4, 30), "evil/'$x@example.net", "body", "", 7, 5, "report", "accepted").spamHit},
		Article: viewContent([]byte(hostileArticle)), RuleGroups: "local.test", Traits: []viewedTrait{
			{spamfilter.SenderAddress, "evil@example.net", "from", `<evil@example\.net>`},
			{spamfilter.SubjectField, "<img src=x onerror=boom()>[U+2066] and", "subject", `^<img src=x onerror=boom\(\)>\x{2066} and$`},
			{spamfilter.Link, "http://casino.example/?a=1&b=2", "url", `^http://casino\.example/\?a=1&b=2$`},
			{spamfilter.PostingHost, "[2001:db8::1]", "host", `^\[2001:db8::1\]$`},
		},
	})
	checkWebExample(t, "spam-article-gone.json", ViewedArticle{
		MessageID: "<sswil23@news.example.net>", Fate: "refused when a reader posted it; no copy is kept", Hits: []spamHit{refused.spamHit}, Traits: []viewedTrait{},
	})
	checkWebExample(t, "spam-article-unknown.json", ViewedArticle{
		MessageID: "<never@example.net>", Fate: "gonn does not know this Message-ID", Hits: []spamHit{}, Traits: []viewedTrait{},
	})
}

// Quotations inside each other make a text a hundred times as long as the article. Only
// what the page shows is made.
func TestADeepQuotationTakesNoMemoryForWhatIsNotShown(t *testing.T) { // Not parallel: it counts what all allocate.
	raw := []byte("From: a@example.net\r\nMIME-Version: 1.0\r\nContent-Type: text/html\r\n\r\n" +
		strings.Repeat("<blockquote>", 100) + strings.Repeat("a<br>", 200_000))
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	content := viewContent(raw)
	runtime.ReadMemStats(&after)
	if !content.TextCut || len(content.Text) != maxViewedText || !strings.HasPrefix(content.Text, strings.Repeat(">", 100)+" a\n>") {
		t.Errorf("%d bytes, cut: %v, %.120q", len(content.Text), content.TextCut, content.Text)
	}
	if took := after.TotalAlloc - before.TotalAlloc; took > 20<<20 {
		t.Errorf("an article of %d bytes took %d bytes of memory", len(raw), took)
	}
}
