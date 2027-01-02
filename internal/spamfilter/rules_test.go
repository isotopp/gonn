package spamfilter

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/spamrules"
)

// ruled makes a filter with these rules.
func ruled(t testing.TB, list ...spamrules.Rule) *Filter {
	t.Helper()
	f := New(DefaultSettings())
	f.PublishRules(rulesOf(t, list...))
	return f
}

func rulesOf(t testing.TB, list ...spamrules.Rule) (rules spamrules.Rules) {
	t.Helper()
	for _, rule := range list {
		var err error
		if rules, err = rules.Put(rule); err != nil {
			t.Fatal(err)
		}
	}
	return rules
}

// written is an article for local.test with this header in place of the usual
// From, Subject and Path, and this body.
func written(t testing.TB, header, body string) Article {
	t.Helper()
	for _, line := range []string{"From: a@example.net", "Subject: Test", "Path: a.example!not-for-mail"} {
		name, _, _ := strings.Cut(line, ":")
		if !strings.Contains("\n"+header, "\n"+name+":") {
			header += line + "\n"
		}
	}
	raw := strings.ReplaceAll(header+"Newsgroups: local.test\nMessage-ID: <1@example.net>\nDate: Tue, 29 Dec 2026 12:00:00 +0000\n\n"+body, "\n", "\r\n")
	parsed, err := article.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return Article{Parsed: parsed, Raw: []byte(raw), Arrived: parsed.PostedAt}
}

// Each field is matched as people read it.
func TestFieldsOfRules(t *testing.T) {
	html := "MIME-Version: 1.0\nContent-Type: text/html; charset=utf-8\n"
	forms := "MIME-Version: 1.0\nContent-Type: multipart/alternative; boundary=b\n"
	const hello = "--b\n\nHello\n--b\nContent-Type: text/html\nContent-Transfer-Encoding: quoted-printable\n\n"
	for _, c := range []struct {
		field           spamrules.Field
		pattern         string
		header, body    string
		other, otherOne string // An article without a hit.
	}{
		{spamrules.From, `^Jürgen <j@example\.net>$`, "From: =?ISO-8859-1?Q?J=FCrgen?= <j@example.net>\n", "", "From: J <j@example.net>\n", ""},
		{spamrules.Subject, "günstig kaufen", "Subject: =?UTF-8?B?R8O8bnN0aWc=?= kaufen\n", "", "", "günstig kaufen\n"},
		{spamrules.Subject, "günstig", "Subject: G\xfcnstig\n", "", "", ""},
		{spamrules.Body, "^you have won$", "MIME-Version: 1.0\nContent-Type: text/plain\nContent-Transfer-Encoding: base64\n", "SGVsbG8KWW91IGhhdmUgd29uCg==\n", "Subject: you have won\n", "no\n"},
		{spamrules.Body, "> quoted|quoted", "", "text\n> quoted\n", "", "text\n"},
		{spamrules.URL, `^https://shop\.example/`, "", "Look at (HTTPS://shop.example/a), now.\n", "", "shop.example/ is not https:// here\n"},
		{spamrules.URL, `^https://shop\.example/a\?b=1$`, html, "<p>Click <a href=\"https://shop.example/a?b=1\">here</a></p>\n", html, "<p>https shop.example</p>\n"},
		// What only the HTML behind a plain text has.
		{spamrules.URL, `^https://shop\.example/$`, forms, hello + "<a href=3D\"https://shop.exa=\nmple/\">here</a>\n--b--\n", forms, hello + "<b>here</b>\n--b--\n"},
		{spamrules.Body, `^cheap pills`, forms, hello + "<p>Cheap <b>pills</b>\n--b--\n", forms, hello + "<!-- cheap pills -->\n--b--\n"},
		{spamrules.URL, `^www\.shop\.example$`, "", "see www.shop.example.\n", "", "see shop.example\n"},
		{spamrules.Host, "^bad@example$", "Injection-Info: site.example; posting-host=\"192.0.2.1\"; posting-account=\"bad@example\"\n", "", "Injection-Info: bad@example\n", ""},
		{spamrules.Host, `^192\.0\.2\.1$`, "Injection-Info: site.example; posting-host=\"192.0.2.1\"; posting-account=\"bad@example\"\n", "", "Subject: 192.0.2.1\n", ""},
		{spamrules.Host, `^192\.0\.2\.1$`, "NNTP-Posting-Host: 192.0.2.1\n", "", "NNTP-Posting-Host: 192.0.2.11\n", ""},
		{spamrules.Host, "^192\\.0\\.2\\.1$", "Injection-Info: site.example\nNNTP-Posting-Host: 192.0.2.1\n", "", "Injection-Info: 192.0.2.1\n", ""},
		{spamrules.Path, `!bad\.example!`, "Path: a.example!bad.example!not-for-mail\n", "", "", ""},
	} {
		f := ruled(t, spamrules.Rule{Name: "r", Field: c.field, Pattern: c.pattern, Action: spamrules.Drop})
		want := Verdict{Hits: []Hit{{Check: ByRule, Rule: "r", Action: Drop}}, Drop: true}
		got := f.Check(written(t, c.header, c.body))
		got.undo = nil
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s %s: %+v; want %+v", c.field, c.pattern, got, want)
		}
		if got := f.Check(written(t, c.other, c.otherOne)); len(got.Hits) != 0 {
			t.Errorf("%s %s hits the other article too: %+v", c.field, c.pattern, got)
		}
	}
}

func TestActionsOfRules(t *testing.T) {
	report := spamrules.Rule{Name: "report", Field: spamrules.Body, Pattern: "buy"}
	drop := spamrules.Rule{Name: "drop", Field: spamrules.Body, Pattern: "buy now", Action: spamrules.Drop}
	accept := spamrules.Rule{Name: "accept", Field: spamrules.From, Pattern: "poster@example", Action: spamrules.Accept}
	many := posted(t, manyGroups(15), "Buy now\r\n")
	crosspost := Hit{Check: Crosspost, Count: 15, Limit: 14, Action: Report}
	reported, dropped := Hit{Check: ByRule, Rule: "report", Action: Report}, Hit{Check: ByRule, Rule: "drop", Action: Drop}
	for _, c := range []struct {
		rules []spamrules.Rule
		want  Verdict
	}{
		{nil, Verdict{Hits: []Hit{crosspost}}},
		{[]spamrules.Rule{report}, Verdict{Hits: []Hit{crosspost, reported}}},
		{[]spamrules.Rule{report, drop}, Verdict{Hits: []Hit{crosspost, reported, dropped}, Drop: true}},
		{[]spamrules.Rule{report, drop, accept}, Verdict{AcceptedBy: "accept"}},
	} {
		f := ruled(t, c.rules...)
		got := f.Check(many)
		got.undo = nil
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%d rules: %+v; want %+v", len(c.rules), got, c.want)
		}
	}
	// What a peer or moderated groups change holds for rules too.
	f := ruled(t, drop)
	many.ReportOnly = true
	if got := f.Check(many); got.Drop || len(got.Hits) != 2 || got.Hits[1].Action != Report {
		t.Errorf("report only: %+v", got)
	}
	many.Moderated = true
	if got := f.Check(many); len(got.Hits) != 0 {
		t.Errorf("moderated: %+v", got)
	}
}

func TestHitsOfRules(t *testing.T) {
	casino := spamrules.Rule{Name: "casino", Field: spamrules.Body, Pattern: "casino"}
	bot := spamrules.Rule{Name: "bot", Field: spamrules.From, Pattern: "bot@", Action: spamrules.Accept}
	f := ruled(t, casino, bot)
	count := func(f *Filter) string {
		var out []string
		for _, hits := range f.RuleHits() {
			out = append(out, strings.Repeat(hits.Name+" ", int(hits.Hits))+hits.Last.UTC().Format(time.TimeOnly))
		}
		return strings.Join(out, ", ")
	}
	expect := func(f *Filter, when, want string) {
		t.Helper()
		if got := count(f); got != want {
			t.Errorf("%s: %q; want %q", when, got, want)
		}
	}
	article := written(t, "", "casino\n")
	f.Check(article)
	verdict := f.Check(article)
	f.Check(written(t, "From: bot@example.net\n", "casino\n"))
	expect(f, "three articles", "bot 12:00:00, casino casino 12:00:00")
	f.Undo(verdict)
	expect(f, "after one was taken back", "bot 12:00:00, casino 12:00:00")

	casino.Action, casino.Comment = spamrules.Drop, "seen"
	f.PublishRules(rulesOf(t, bot, casino))
	expect(f, "with another action", "bot 12:00:00, casino 12:00:00")
	saved := f.RuleHits()
	casino.Pattern = "poker"
	f.PublishRules(rulesOf(t, bot, casino))
	expect(f, "with another pattern", "bot 12:00:00")

	next := ruled(t, casino, bot)
	next.RestoreRuleHits(saved)
	expect(next, "after a restart", "bot 12:00:00")
}

// The body is cut, at whole characters.
// The rules with the most hits come first, whether they hit since the start or before.
func TestTheRulesWithTheMostHits(t *testing.T) {
	word := func(name string) spamrules.Rule {
		return spamrules.Rule{Name: name, Field: spamrules.Body, Pattern: name}
	}
	f := ruled(t, word("one"), word("two"), word("none"), word("also"))
	f.Check(written(t, "", "two\n"))
	f.Check(written(t, "", "two one\n"))
	for n, want := range map[int]string{0: "[]", 2: "[two one]", 3: "[two one also]", 9: "[two one also none]"} {
		if got := fmt.Sprint(f.TopRules(n)); got != want {
			t.Errorf("%d: %s; want %s", n, got, want)
		}
	}
}

func TestLongBodies(t *testing.T) {
	f := ruled(t, spamrules.Rule{Name: "end", Field: spamrules.Body, Pattern: "casino"}, spamrules.Rule{Name: "bad", Field: spamrules.Body, Pattern: "\uFFFD"})
	long := strings.Repeat("ü", spamrules.MaxText/2)
	if got := f.Check(written(t, "", "a"+long+"casino\n")); len(got.Hits) != 0 {
		t.Errorf("behind the limit: %+v", got)
	}
	if got := f.Check(written(t, "", "casino\n"+long)); len(got.Hits) != 1 {
		t.Errorf("before the limit: %+v", got)
	}
}

// No more of a body is decoded than the rules search.
func TestLongBodiesAreNotDecoded(t *testing.T) {
	for _, contentType := range []string{"text/plain", "text/html"} {
		s := subject{Article: written(t, "Content-Type: "+contentType+"\n", strings.Repeat("a line\n", 40_000))}
		if texts, _ := s.text(); len(texts) > spamrules.MaxText || len(texts) < spamrules.MaxText*3/4 {
			t.Errorf("%s: %d bytes decoded", contentType, len(texts))
		}
	}
}

// Articles that are checked at the same time do not see each other's texts, although
// their memory is used again.
func TestRulesOnManyArticlesAtOnce(t *testing.T) {
	const kinds = 8
	var rules []spamrules.Rule
	for _, field := range []spamrules.Field{spamrules.Subject, spamrules.Body, spamrules.URL} {
		for i := range kinds {
			rules = append(rules, spamrules.Rule{Name: fmt.Sprint(field, i), Field: field, Pattern: fmt.Sprintf("word%d.*end", i)})
		}
	}
	f := ruled(t, rules...)
	f.Publish(countless())
	var wait sync.WaitGroup
	for i := range kinds {
		text := fmt.Sprintf("https://word%d.example/end\n", i)
		candidate := written(t, "Subject: "+text, strings.Repeat("some line\n", i*50)+text)
		wait.Go(func() {
			for range 300 {
				if got := f.Check(candidate); len(got.Hits) != 3 || got.Hits[1].Rule != fmt.Sprint("body", i) {
					t.Errorf("article %d: %+v", i, got.Hits)
					return
				}
			}
		})
	}
	wait.Wait()
}

func BenchmarkRulesOnNoise(b *testing.B) {
	for _, contentType := range []string{"text/plain", "text/html"} {
		b.Run(contentType, func(b *testing.B) {
			f := ruled(b, hundredRules()...)
			candidate := post{headers: "Content-Type: " + contentType + "\r\n", body: eightBit(128 << 10), date: noon}.article(b)
			b.ReportAllocs()
			for b.Loop() {
				f.Check(candidate)
			}
		})
	}
}

func BenchmarkRules(b *testing.B) {
	body := strings.Repeat("An ordinary line of text, as people write them.\n", 42)
	base64 := "MIME-Version: 1.0\nContent-Type: text/plain; charset=utf-8\n"
	for _, c := range []struct {
		name  string
		field spamrules.Field
	}{{"subject", spamrules.Subject}, {"body", spamrules.Body}, {"url", spamrules.URL}} {
		b.Run(c.name, func(b *testing.B) {
			f := ruled(b, spamrules.Rule{Name: "r", Field: c.field, Pattern: "casino"})
			candidate := written(b, base64, body)
			b.ReportAllocs()
			for b.Loop() {
				f.Check(candidate)
			}
		})
	}
}

// An article that an accept rule lets through does not count, whatever it repeats.
func TestAcceptedArticlesDoNotCount(t *testing.T) {
	f := ruled(t, spamrules.Rule{Name: "bot", Field: spamrules.From, Pattern: "bot@", Action: spamrules.Accept})
	for range 50 {
		if got := f.Check(post{from: "bot@example.net", headers: account, body: words, date: noon}.article(t)); len(got.Hits) != 0 || got.AcceptedBy != "bot" {
			t.Fatalf("%+v", got)
		}
	}
	for _, table := range f.Tables() {
		if table.Keys != 0 {
			t.Errorf("%+v", table)
		}
	}
}

// What a long field has before the address or a parameter does not hide it.
func TestLongFieldsOfRules(t *testing.T) {
	pad := strings.Repeat("\n "+strings.Repeat("x", 70), 70)
	encoded := strings.Repeat("\n =?utf-8?Q?J=C3=BCrgen_and_all_of_his_other_names?=", 100)
	for name, c := range map[string]struct {
		field           spamrules.Field
		pattern, header string
	}{
		"a long name":             {spamrules.From, `^Name x.* <joe@example\.net>$`, "From: Name" + pad + "\n <joe@example.net>\n"},
		"in quotation marks":      {spamrules.From, `<joe@example\.net>$`, "From: \"Name" + pad + "\"\n <joe@example.net>\n"},
		"encoded":                 {spamrules.From, `^Jürgen.* <joe@example\.net>$`, "From:" + encoded + "\n <joe@example.net>\n"},
		"behind a comment":        {spamrules.From, `<joe@example\.net>$`, "From: Joe (" + pad + ")\n <joe@example.net>\n"},
		"cut within the address":  {spamrules.From, `<joe@example\.net>$`, "From: " + strings.Repeat("x", maxField-6) + " <joe@example.net>\n"},
		"before a long comment":   {spamrules.From, `^joe@example\.net \(`, "From: joe@example.net (" + pad + ")\n"},
		"a long address":          {spamrules.From, `@example\.net>$`, "From: Joe <" + strings.Repeat("x", 9000) + "@example.net>\n"},
		"a host behind a long ID": {spamrules.Host, `^192\.0\.2\.1$`, "Injection-Info: news.example; logging-data=\"" + pad + "\";\n posting-host=\"192.0.2.1\"\n"},
	} {
		f := ruled(t, spamrules.Rule{Name: "r", Field: c.field, Pattern: c.pattern})
		if got := f.Check(written(t, c.header, "")); len(got.Hits) != 1 {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// Nothing is added to a field whose address is there, and no field is longer than
	// the rules may read.
	for name, from := range map[string]string{
		"twice":  "Joe <joe@example.net> (" + pad + ")",
		"others": "Joe <joe@example.net>, Ann" + pad + " <ann@example.net>",
		"huge":   strings.Repeat("é", 60_000) + "@example.net",
	} {
		s := subject{Article: written(t, "From: "+from+"\n", "")}
		if text := string(s.ruleText(spamrules.From)); len(text) > 3*maxField || strings.Count(text, "joe@example.net") > 1 || strings.Contains(text, "ann@") {
			t.Errorf("%s: %d bytes: %.60q", name, len(text), text)
		}
	}
	f := New(only(Host))
	long := post{headers: "Injection-Info: news.example; logging-data=\"" + strings.Repeat("x", 5000) + "\"; posting-account=joe\r\n", date: noon}
	hits := 0
	for range 21 {
		if f.send(t, long) > 0 {
			hits++
		}
	}
	if hits != 1 {
		t.Errorf("the check host: %d hits of 21 articles", hits)
	}
}

// Rules that cost much do not keep the others from their turn. An article that an accept
// rule might have let through is not dropped by a rule.
func TestCostlyRules(t *testing.T) {
	costly := func(name string, action spamrules.Action) spamrules.Rule {
		return spamrules.Rule{Name: name, Field: spamrules.Body, Pattern: name + ".{0,400}zzz", Action: action}
	}
	exact := spamrules.Rule{Name: "exact", Field: spamrules.Body, Pattern: "wonderful watches", Action: spamrules.Drop}
	from := spamrules.Rule{Name: "from", Field: spamrules.From, Pattern: `^spam.*@example\.net$`, Action: spamrules.Drop}
	body := "alpha beta gamma\n" + strings.ReplaceAll(words, "\r", "") + strings.Repeat("some more of it\n", 5000)
	for name, c := range map[string]struct {
		action spamrules.Action
		drop   bool
	}{"drop": {spamrules.Drop, true}, "accept": {spamrules.Accept, false}} {
		f := ruled(t, costly("alpha", c.action), costly("beta", c.action), costly("gamma", c.action), exact, from)
		f.Publish(countless())
		got := f.Check(written(t, "From: spammer@example.net\n", body))
		if len(got.Hits) != 2 || got.Hits[0].Rule != "exact" || got.Hits[1].Rule != "from" || got.Drop != c.drop || f.RulesCut() != 1 {
			t.Errorf("three costly rules that %s: %+v, %d cut", name, got, f.RulesCut())
		}
	}
}
