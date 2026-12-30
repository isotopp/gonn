package spamrules

import (
	"math/rand/v2"
	"regexp/syntax"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"
)

func TestThePlaceOfAnError(t *testing.T) {
	for _, marked := range []string{
		`casino«(»a|b`, `(a)(b|«(»c(d)`, `a(b)«)»c)`, `[(]«(»[)]`, `\(«(»\)`, `\Q(\E«)»`, `[a]b«[a»`, `[[:alpha:](]«)»`, `(?i)«(»`, `[*-[:alpha:]«(»]`, `[\d-[:alpha:](]«(»`, `[a-b-[:alpha:](]«(»`,
		`\*«**»`, `a«**»b**`, `«*»a`, `«*»*a`, `x{2}«{1001}»`, `b-a[«b-a»]`, `é[«é-z»]`, `«\p{Nope}»`, `\\«\y»`, `(?i)«(?=»a)`,
		`(?P<a>b)«(?P<a b>»c)(?P<a b>`, `abc«\»`,
	} {
		before, rest, _ := strings.Cut(marked, "«")
		wrong, _, _ := strings.Cut(rest, "»")
		pattern := strings.NewReplacer("«", "", "»", "").Replace(marked)
		if start, end := placeOf(pattern); start != len(before) || end != len(before)+len(wrong) {
			t.Errorf("%s: %d to %d", marked, start, end)
		}
	}
	for _, pattern := range []string{"", "abc", "(a|b)", strings.Repeat("(", 1001) + strings.Repeat(")", 1001), "(casino)?"} {
		if start, end := placeOf(pattern); start != 0 || end != 0 {
			t.Errorf("%.20q: %d to %d", pattern, start, end)
		}
	}
}

// The parser cuts the wrong part out of the pattern, so its address tells where it was.
// placeOf must not go by that, but the test can. Parentheses are paired by the parser too.
func TestThePlacesOfRandomErrors(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	pieces := []string{"(", ")", "[", "]", `\`, "*", "+", "?", "{2}", "{1001}", "a", "b", "-", "^", "|", "é", `\Q`, `\E`, "(?i", "(?P<n>", "[:alpha:]", `\d`, "(?"}
	fails := func(pattern string) *syntax.Error {
		_, err := syntax.Parse(pattern, syntax.Perl)
		failure, _ := err.(*syntax.Error)
		return failure
	}
	seen := map[syntax.ErrorCode]int{}
	for range 20000 {
		var made strings.Builder
		for range 1 + random.IntN(9) {
			made.WriteString(pieces[random.IntN(len(pieces))])
		}
		pattern := made.String()
		whole := flags + pattern
		failure := fails(whole)
		if failure == nil {
			continue
		}
		seen[failure.Code]++
		start, end := placeOf(pattern)
		right := false
		switch failure.Code {
		case syntax.ErrTrailingBackslash:
			right = start == len(pattern)-1
		case syntax.ErrUnexpectedParen:
			before, with := fails(pattern[:start]), fails(pattern[:end])
			right = pattern[start:end] == ")" && (before == nil || before.Code != failure.Code) && with != nil && with.Code == failure.Code
		case syntax.ErrMissingParen:
			// With another atom in its place, one ) less is missing.
			missing := func(pattern string) int {
				return slices.IndexFunc(make([]int, 12), func(int) bool { pattern += ")"; return fails(pattern) == nil })
			}
			right = pattern[start:end] == "(" && (strings.HasPrefix(pattern[end:], "?") || strings.Contains(pattern, `\Q`) || missing(pattern[:start]+"(?:)"+pattern[end:]) == missing(pattern)-1 ||
				missing(pattern) == 0 && fails(pattern[:start]+"(?:)"+pattern[end:]) == nil)
		default:
			at := int(uintptr(unsafe.Pointer(unsafe.StringData(failure.Expr)))-uintptr(unsafe.Pointer(unsafe.StringData(whole)))) - len(flags)
			right = start == at && end == at+len(failure.Expr)
		}
		if !right {
			t.Errorf("%q: %v: %d to %d", pattern, failure, start, end)
		}
	}
	if len(seen) < 7 {
		t.Errorf("the errors were %v", seen)
	}
}

func TestCheckHasAllProblems(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.Local)
	checked := Check(Rule{Name: "a b", Field: "to", Pattern: "é(b", Action: "off", Groups: "a..b", Comment: "a\nb", Until: "soon"}, now)
	var parts []string
	for _, problem := range checked.Problems {
		parts = append(parts, problem.Part)
		if problem.Text == "" || (problem.Part == "pattern") != (problem.End > 0) {
			t.Errorf("%+v", problem)
		}
	}
	if got := strings.Join(parts, " "); got != "name field action comment until groups pattern" {
		t.Errorf("problems with %s", got)
	}
	if last := checked.Problems[len(checked.Problems)-1]; last.Start != 2 || last.End != 3 || strings.Contains(last.Text, flags) {
		t.Errorf("%+v", last)
	}
	good := Rule{Name: "a", Field: Body, Pattern: `\d{9}`, Until: "2026-12-29"}
	if checked := Check(good, now); len(checked.Problems) != 0 || !checked.Over || !checked.OnEveryArticle {
		t.Errorf("%+v", checked)
	}
	good.Pattern, good.Until = strings.Repeat("a", MaxPattern), "2026-12-30"
	if checked := Check(good, now); len(checked.Problems) == 0 || checked.Over || checked.OnEveryArticle {
		// As many letters have more instructions than are allowed.
		t.Errorf("%+v", checked)
	}
}

// The place of an error takes a few tries of the parser, whatever is in the pattern.
func TestTheWorkForThePlaceOfAnError(t *testing.T) {
	for _, pattern := range []string{
		strings.Repeat("(?i)", 480) + "(?i",
		strings.Repeat("(?P<n", 390) + "(?P<n",
		strings.Repeat("(a", 400) + strings.Repeat("**", 500),
		strings.Repeat(`\\y`, 600) + `\y`,
	} {
		used := testing.AllocsPerRun(1, func() { placeOf(pattern) })
		once := testing.AllocsPerRun(1, func() { _, _ = syntax.Parse(flags+pattern, syntax.Perl) })
		if used > 20*once+100 {
			t.Errorf("%.20q: %v allocations, and %v for a try", pattern, used, once)
		}
	}
}

// Many errors in the largest pattern do not take long to find.
func TestTheLargestPatternWithErrors(t *testing.T) {
	began := time.Now()
	for _, piece := range []string{"**", "(", "[", ")", `\y`, "[b-a]", "(?P<", "((a*)*"} {
		placeOf(strings.Repeat("a", MaxPattern/2) + strings.Repeat(piece, MaxPattern/2/len(piece)))
	}
	if took := time.Since(began); took > time.Minute {
		t.Errorf("it took %s", took)
	}
	t.Log(time.Since(began))
}

func TestExplain(t *testing.T) {
	for _, c := range []struct {
		pattern, groups, text string
		want                  Explained
	}{
		{"casino", "", "Our CASINO, your casino", Explained{InGroups: true, Start: 4, End: 10, Found: true}},
		{"casino", "alt.*", "a casino", Explained{Start: 2, End: 8, Found: true}},
		{"^b.*$", "local.*", "a\nbcd\ne", Explained{InGroups: true, Start: 2, End: 5, Found: true}},
		{`\b`, "", "abc", Explained{InGroups: true, Found: true}},
		{"casino", "", "nothing", Explained{InGroups: true}},
		{".", "", "", Explained{InGroups: true}},
	} {
		rules, err := Alone(Rule{Field: Body, Pattern: c.pattern, Groups: c.groups})
		if err != nil {
			t.Fatal(err)
		}
		article := Article{Groups: []string{"local.a"}, Text: always(c.text)}
		got := rules.Explain(article)
		if string(got.Text) != c.text {
			t.Errorf("%s looked at %q", c.pattern, got.Text)
		}
		if got.Text = nil; got.InGroups != c.want.InGroups || got.Start != c.want.Start || got.End != c.want.End || got.Found != c.want.Found {
			t.Errorf("%s: %+v; want %+v", c.pattern, got, c.want)
		}
		if fits := len(rules.Search(article).Rules) > 0; fits != (got.Found && got.InGroups) {
			t.Errorf("%s: Search says %t", c.pattern, fits)
		}
	}
}

// Patterns on which an engine that goes back takes longer than the universe is old. The
// largest text with the largest pattern is the most that a check costs.
func TestExplainNeverStalls(t *testing.T) {
	text := always(strings.Repeat("a", MaxText))
	for _, pattern := range []string{`(a+)+b`, `(a|aa)+$b`, `(a|a?)+b`, `(.*)(.*)(.*)(.*)(.*)b`, `(a?){240}b`} {
		rules, err := Alone(Rule{Field: Body, Pattern: pattern})
		if err != nil {
			t.Fatalf("%s: %v", pattern, err)
		}
		began := time.Now()
		if got := rules.Explain(Article{Text: text}); got.Found {
			t.Errorf("%s fits at %d", pattern, got.Start)
		}
		took := time.Since(began)
		t.Logf("%s: %s", pattern, took)
		if took > time.Minute {
			t.Errorf("%s took %s", pattern, took)
		}
	}
}
