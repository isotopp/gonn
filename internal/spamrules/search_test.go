package spamrules

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"testing"
	"time"
)

// searchFor runs rules, each written as "action field pattern", on texts.
func searchFor(t *testing.T, texts map[Field]string, lines ...string) Found {
	t.Helper()
	var list []Rule
	for i, line := range lines {
		words := strings.SplitN(line, " ", 3)
		list = append(list, Rule{Name: fmt.Sprint(i), Action: Action(words[0]), Field: Field(words[1]), Pattern: words[2]})
	}
	rules, err := Rules{}.with(list)
	if err != nil {
		t.Fatal(err)
	}
	asked := map[Field]int{}
	found := rules.Search(Article{Groups: []string{"local.a"}, Arrived: time.Now(), Text: func(field Field) []byte {
		if asked[field]++; asked[field] > 1 {
			t.Errorf("asked again for %s", field)
		}
		return []byte(texts[field])
	}})
	for field := range asked {
		if !slices.ContainsFunc(list, func(rule Rule) bool { return rule.Field == field }) {
			t.Errorf("asked for %s, which no rule needs", field)
		}
	}
	return found
}

// always is a text for every field.
func always(text string) func(Field) []byte {
	content := []byte(text)
	return func(Field) []byte { return content }
}

func TestSearch(t *testing.T) {
	texts := map[Field]string{
		Subject: "Get RICH quick", Body: "first line\nBuy it now\nУЖЕ здесь", From: "A <a@example.net>",
		URL: "https://shop.example/a\nhttp://other.example", Path: "a!b",
	}
	for _, c := range []struct {
		rules    []string
		want     []int
		accepted bool
	}{
		{[]string{"report subject rich", "drop subject poor", "drop body ^buy it now$"}, []int{0, 2}, false},
		{[]string{"drop subject rich", "accept from a@example"}, []int{1}, true},
		{[]string{"drop subject rich", "accept from b@example"}, []int{0}, false},
		{[]string{"drop subject (?-i)rich", "drop subject (?-i)RICH"}, []int{1}, false},
		{[]string{"drop body уже", "drop body уж.*сь"}, []int{0, 1}, false},
		{[]string{"drop body line.buy", "drop body (?s)line.buy"}, []int{1}, false},
		{[]string{`drop url ^https?://[^/]*\bother\.example$`}, []int{0}, false},
		{[]string{"drop host .", "drop path ."}, []int{1}, false},
		{[]string{`drop body \d`, `drop body \w+ \w+`}, []int{1}, false},
	} {
		if got := searchFor(t, texts, c.rules...); !slices.Equal(got.Rules, c.want) || got.Accepted != c.accepted || got.Cut {
			t.Errorf("%q: %+v; want %v", c.rules, got, c.want)
		}
	}
}

func TestGroupsOfARule(t *testing.T) {
	rules := parse(t, "rules:\n  - {name: a, field: body, pattern: abc, groups: 'alt.*,!alt.good'}\n")
	for _, c := range []struct {
		groups []string
		hit    bool
	}{{[]string{"alt.x"}, true}, {[]string{"alt.good"}, false}, {[]string{"alt.good", "alt.x"}, true}, {[]string{"local.x"}, false}} {
		asked := false
		found := rules.Search(Article{Groups: c.groups, Text: func(Field) []byte { asked = true; return []byte("abc") }})
		if len(found.Rules) > 0 != c.hit || asked != c.hit {
			t.Errorf("%q: %+v, asked for the body: %t", c.groups, found, asked)
		}
	}
}

func TestLiterals(t *testing.T) {
	for pattern, want := range map[string]string{
		"Casino":                   "= casino",
		"casino|poker":             "= casino poker",
		"v[i1!]agra":               "= v!agra v1agra viagra",
		"(foo|bar)s?":              "= foos foo bars bar",
		`\bcasino\b`:               "casino",
		`buy.*(cheap|now) +pills`:  "pills",
		`https?://[^/]*casino`:     "casino",
		`(casino.*bonus|poker\d+)`: "casino poker",
		"(?-i)Casino":              "casino",
		"(?-i)123":                 "= 123",
		"(abc)+":                   "abc",
		"ab":                       "",
		"casino|ab":                "",
		`\d{10,}`:                  "",
		"[a-z]+casino[a-z]":        "casino",
		"a{3}":                     "= aaa",
		"ſtraße":                   "= straße",
	} {
		rules, err := Rules{}.Put(Rule{Name: "a", Field: Body, Pattern: pattern})
		if err != nil {
			t.Fatal(err)
		}
		got := strings.Join(rules.rules[0].literals, " ")
		if rules.rules[0].exact {
			got = "= " + got
		}
		if got != want {
			t.Errorf("%s: literals %q; want %q", pattern, got, want)
		}
	}
}

// The search finds just what the regular expressions find by themselves, for
// patterns and texts of few different characters, so that many fit.
func TestSearchAgainstRegexp(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	pick := func(from ...string) string { return from[random.IntN(len(from))] }
	var pattern func(depth int) string
	pattern = func(depth int) string {
		if depth == 0 {
			return pick("a", "B", "k", "s", "ß", "ab", "Kas", "ska", "[ab]", "[^a]", ".", "[K]", "(?-i:k)", "(?-i:Ab)", "[ks]", "^", "$", `\b`, "д", "Дs")
		}
		x, y := pattern(depth-1), pattern(depth-1)
		return pick(x+y, x+y, x+y, x+"|"+y, "("+x+"|"+y+")"+x, "("+x+")*"+y, "("+x+")+"+y, "("+x+")?"+y, "("+x+"){2}"+y)
	}
	text := func() string {
		var out strings.Builder
		for range random.IntN(30) {
			out.WriteString(pick("a", "A", "b", "B", "k", "K", "\u212A", "s", "S", "ſ", "ß", "ẞ", "д", "Д", "\n", "\uFFFD"))
		}
		return out.String()
	}
	tried, hits, filtered := 0, 0, 0
	for range 3000 {
		p := pattern(1 + random.IntN(3))
		rules, err := Rules{}.Put(Rule{Name: "a", Field: Body, Pattern: p})
		if err != nil {
			continue // It fits an empty text.
		}
		if !rules.OnEveryArticle(0) {
			filtered++
		}
		plain := regexp.MustCompile(flags + p)
		for range 20 {
			body := text()
			want := plain.MatchString(body)
			tried++
			if want {
				hits++
			}
			if got := rules.Search(Article{Text: always(body)}); len(got.Rules) > 0 != want {
				t.Fatalf("%s on %q: %t; want %t, literals %q, exact %t", p, body, !want, want, rules.rules[0].literals, rules.rules[0].exact)
			}
		}
	}
	if hits < tried/20 || filtered < 300 {
		t.Errorf("%d of %d texts fit, %d patterns had literals: this tests little", hits, tried, filtered)
	}
}

// An article can name so many groups that a look at each one for each rule takes
// long. Rules that were not tried for that are not passed over in silence.
func TestGroupWorkHasALimit(t *testing.T) {
	many := make([]string, 20_000)
	for i := range many {
		many[i] = fmt.Sprintf("local.g%d", i)
	}
	scope := func(i int) string { return fmt.Sprintf("alt.a%d", i) + strings.Repeat(",alt.b", 9) }
	for _, c := range []struct {
		name     string
		patterns int
		groups   []string
		cut      bool
	}{
		{"one pattern for all rules", 1, many, false},
		{"a pattern for each rule", 1000, many, true},
		{"a usual article", 1000, many[:20], false},
	} {
		list := make([]Rule, 1000)
		for i := range list {
			list[i] = Rule{Name: fmt.Sprint(i), Field: Body, Pattern: "abc", Groups: scope(i % c.patterns)}
		}
		list[999].Groups = ""
		rules, err := Rules{}.with(list)
		if err != nil {
			t.Fatal(err)
		}
		found := rules.Search(Article{Groups: c.groups, Text: always("abc")})
		if !slices.Equal(found.Rules, []int{999}) || found.Cut != c.cut {
			t.Errorf("%s: %+v; want the rule for all groups, cut %t", c.name, found, c.cut)
		}
	}
	// Also if no field is looked at.
	rules, err := Rules{}.Put(Rule{Name: "a", Field: Body, Pattern: "abc", Groups: "alt.x" + strings.Repeat(",alt.b", 300)})
	if err != nil {
		t.Fatal(err)
	}
	if found := rules.Search(Article{Groups: many}); !found.Cut || len(found.Rules) != 0 {
		t.Errorf("one long pattern: %+v", found)
	}
}

// Patterns that take other engines forever take this one a moment.
func TestPatternsThatStallOtherEngines(t *testing.T) {
	long := strings.Repeat("a", MaxText)
	if found := searchFor(t, map[Field]string{Body: long}, "drop body (a+)+$x", "drop body (a|aa)+b", "drop body (.*)*casino"); len(found.Rules) != 0 || found.Cut {
		t.Errorf("found %+v", found)
	}
}

// The work on an article has a limit, whatever the time that it really takes: these
// patterns are large, but fail at the first character.
func TestWorkHasALimit(t *testing.T) {
	texts := map[Field]string{Body: strings.Repeat("a", MaxText)}
	large := `report body (?-m)^b[a-z]{900}`
	if found := searchFor(t, texts, large, "report body aaa"); !slices.Equal(found.Rules, []int{1}) || found.Cut {
		t.Errorf("one large pattern: %+v", found)
	}
	// Exact rules, and those that still fit, have their turn behind the limit.
	if found := searchFor(t, texts, "report body aaa", large, large, "report body aaaa", "report body aaa.*a"); !slices.Equal(found.Rules, []int{0, 3, 4}) || !found.Cut || found.AcceptCut {
		t.Errorf("two large patterns: %+v", found)
	}
	accept := strings.Replace(large, "report", "accept", 1)
	if found := searchFor(t, texts, accept, accept, "drop body aaa"); !slices.Equal(found.Rules, []int{2}) || found.Accepted || !found.Cut || !found.AcceptCut {
		t.Errorf("two large accept rules: %+v", found)
	}
	if found := searchFor(t, texts, accept, accept, "drop body aaa", "accept body aaaa"); !slices.Equal(found.Rules, []int{3}) || !found.Accepted {
		t.Errorf("an exact accept rule behind them: %+v", found)
	}
	// An accept rule has its turn first, wherever it is.
	if found := searchFor(t, texts, large, large, "accept body a.*a"); !found.Accepted || found.Cut {
		t.Errorf("the accept rule: %+v", found)
	}
}

func FuzzLiterals(f *testing.F) {
	f.Add("(foo|b[ar]z?)+x", "fooBAZx")
	f.Fuzz(func(t *testing.T, pattern, text string) {
		text = strings.ToValidUTF8(text, "?")
		if parsed, err := syntax.Parse(flags+pattern, syntax.Perl); err != nil || len(text) > 1000 || len(parsed.String()) > 200 {
			t.Skip()
		}
		rules, err := Rules{}.Put(Rule{Name: "a", Field: Body, Pattern: pattern})
		if err != nil || text == "" {
			t.Skip()
		}
		want := regexp.MustCompile(flags + pattern).MatchString(text)
		if got := rules.Search(Article{Text: always(text)}); len(got.Rules) > 0 != want {
			t.Errorf("%q on %q: %t", pattern, text, !want)
		}
	})
}
