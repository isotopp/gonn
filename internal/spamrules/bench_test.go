package spamrules

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

// words makes invented words that are the same in each run.
func words(random *rand.Rand, n int) []string {
	list := make([]string, n)
	for i := range list {
		var word strings.Builder
		for range 2 + random.IntN(4) {
			word.WriteString([]string{"ba", "ce", "di", "fo", "gu", "ka", "le", "mi", "no", "pu", "ra", "se", "ti", "vo", "xu", "zen", "ing", "er", "st", "th"}[random.IntN(20)])
		}
		list[i] = word.String()
	}
	return list
}

// benchmarkRules are n rules as an operator may write them: words, phrases, sites
// and a few patterns.
func benchmarkRules(b *testing.B, vocabulary []string, n int, extra ...string) Rules {
	random := rand.New(rand.NewPCG(3, 4))
	word := func() string { return vocabulary[random.IntN(len(vocabulary))] }
	var list []Rule
	for i := range n {
		field := []Field{Subject, Body, Body, URL, From}[i%5]
		pattern := word() + " " + word()
		switch i % 4 {
		case 1:
			pattern = word() + `\.example`
		case 2:
			pattern = `\b` + word() + `.{0,20}` + word() + word()
		}
		list = append(list, Rule{Name: fmt.Sprint(i), Field: field, Pattern: pattern})
	}
	for i, pattern := range extra {
		list[i].Field, list[i].Pattern = Body, pattern
	}
	rules, err := Rules{}.with(list)
	if err != nil {
		b.Fatal(err)
	}
	return rules
}

func BenchmarkSearch(b *testing.B) {
	vocabulary := words(rand.New(rand.NewPCG(1, 2)), 5000)
	text := func(size int, from []string) string {
		random := rand.New(rand.NewPCG(5, 6))
		var out strings.Builder
		for out.Len() < size {
			out.WriteString(from[random.IntN(len(from))])
			out.WriteString([]string{" ", " ", " ", " ", " ", ", ", "\n"}[random.IntN(7)])
		}
		return out.String()[:size]
	}
	cyrillic := strings.NewReplacer("a", "а", "e", "е", "i", "и", "o", "о", "u", "у", "t", "т", "n", "н", "r", "р", "s", "с").Replace
	for _, c := range []struct {
		name  string
		rules Rules
		body  string
	}{
		{"100 rules, 2 kB", benchmarkRules(b, vocabulary, 100), text(2<<10, vocabulary)},
		{"1000 rules, 2 kB", benchmarkRules(b, vocabulary, 1000), text(2<<10, vocabulary)},
		{"1000 rules, 2 kB, 10 without literals", benchmarkRules(b, vocabulary, 1000, slowPatterns()...), text(2<<10, vocabulary)},
		{"1000 rules, 2 kB, Cyrillic", benchmarkRules(b, vocabulary, 1000), cyrillic(text(1500, vocabulary))},
		{"1000 rules, 64 kB", benchmarkRules(b, vocabulary, 1000), text(MaxText, vocabulary)},
		{"1000 rules, 64 kB of their words", benchmarkRules(b, vocabulary[:300], 1000), text(MaxText, vocabulary[:300])},
	} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			body, url, other := []byte(c.body), []byte("https://www.example.org/a/page"), []byte("Re: some words of a header field")
			var found Found
			for b.Loop() {
				found = c.rules.Search(Article{Text: func(field Field) []byte {
					switch field {
					case Body:
						return body
					case URL:
						return url
					}
					return other
				}})
			}
			b.ReportMetric(float64(len(found.Rules)), "hits")
			if found.Cut {
				b.ReportMetric(1, "cut")
			}
		})
	}
	// The most work that an article can cause.
	hostile := make([]string, 1000)
	for i := range hostile {
		hostile[i] = `aaa.*x\d`
	}
	worst, long := benchmarkRules(b, vocabulary, 1000, hostile...), strings.Repeat("a", MaxText)
	b.Run("1000 rules that all have to be tried, 64 kB", func(b *testing.B) {
		for b.Loop() {
			worst.Search(Article{Text: always(long)})
		}
	})
	// An ordinary article, one regular expression after the other.
	rules, body := benchmarkRules(b, vocabulary, 1000), text(2<<10, vocabulary)
	b.Run("1000 rules, 2 kB, one by one", func(b *testing.B) {
		for b.Loop() {
			for _, rule := range rules.rules {
				rule.pattern.MatchString(body)
			}
		}
	})
}

// 1,000 rules with a group pattern of their own.
func BenchmarkGroupsOfRules(b *testing.B) {
	list := make([]Rule, 1000)
	for i := range list {
		list[i] = Rule{Name: fmt.Sprint(i), Field: Body, Pattern: "abc", Groups: fmt.Sprintf("alt.a%d", i) + strings.Repeat(",alt.b", 9)}
	}
	rules, err := Rules{}.with(list)
	if err != nil {
		b.Fatal(err)
	}
	for _, n := range []int{1, 20, 18_730} {
		names := make([]string, n)
		for i := range names {
			names[i] = fmt.Sprintf("local.g%d", i)
		}
		b.Run(fmt.Sprintf("%d groups", n), func(b *testing.B) {
			for b.Loop() {
				rules.Search(Article{Groups: names, Text: always("abc")})
			}
		})
	}
}

func slowPatterns() []string {
	patterns := make([]string, 10)
	for i := range patterns {
		patterns[i] = fmt.Sprintf(`\d{%d,}`, 8+i)
	}
	return patterns
}

func BenchmarkParse(b *testing.B) {
	rules := benchmarkRules(b, words(rand.New(rand.NewPCG(1, 2)), 5000), 1000)
	for b.Loop() {
		if _, err := Parse([]byte(rules.text)); err != nil {
			b.Fatal(err)
		}
	}
}
