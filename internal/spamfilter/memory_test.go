package spamfilter

import (
	"fmt"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/spamrules"
)

// hundredRules are 25 rules for each of subject, from, body and url, none of which
// fits the articles of the benchmarks.
func hundredRules() (list []spamrules.Rule) {
	for i := range 25 {
		for _, rule := range []spamrules.Rule{
			{Field: spamrules.Subject, Pattern: fmt.Sprintf("casino%d|roulette%d", i, i)},
			{Field: spamrules.From, Pattern: fmt.Sprintf(`spammer%d@.*\.example`, i)},
			{Field: spamrules.Body, Pattern: fmt.Sprintf(`cheap pills%d.*now`, i)},
			{Field: spamrules.URL, Pattern: fmt.Sprintf(`^https?://([^/]*\.)?shop%d\.example/`, i)},
		} {
			rule.Name = fmt.Sprintf("%s%d", rule.Field, i)
			list = append(list, rule)
		}
	}
	return list
}

// What the filter leaves for the garbage collector, which is most of its cost for
// the memory of the daemon.
func BenchmarkMemory(b *testing.B) {
	body := strings.Repeat("An ordinary line of text, as people write them in a newsgroup.\r\n", 31) + "See https://www.example.org/a/page\r\n"
	const mime = "MIME-Version: 1.0\r\nContent-Transfer-Encoding: 8bit\r\nContent-Type: "
	alternative := multipart("Content-Type: text/plain; charset=UTF-8\r\n\r\n"+body[:1000], "Content-Type: text/html; charset=UTF-8\r\n\r\n<p>"+body[:1000]+"</p>")
	for _, c := range []struct{ name, headers, body string }{
		{"plain", mime + "text/plain; charset=UTF-8\r\n", body},
		{"no MIME", "", body},
		{"HTML", mime + "text/html; charset=UTF-8\r\n", "<p>" + body + "</p>"},
		{"alternative", mime + "multipart/alternative; boundary=b\r\n", alternative},
	} {
		candidate := post{headers: account + c.headers, body: c.body, date: noon}.article(b)
		for _, rules := range [][]spamrules.Rule{nil, hundredRules()} {
			b.Run(fmt.Sprintf("%s, %d rules", c.name, len(rules)), func(b *testing.B) {
				f := ruled(b, rules...)
				b.ReportAllocs()
				for b.Loop() {
					f.Check(candidate)
				}
			})
		}
	}
}
