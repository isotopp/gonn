package spamfilter

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/spamrules"
)

func traitsOf(t *testing.T, header, body string) (list []string) {
	t.Helper()
	candidate := written(t, header, body)
	f := New(DefaultSettings())
	for _, trait := range f.Traits(candidate) {
		list = append(list, fmt.Sprintf("%s %s %s", trait.Kind, trait.Field, trait.Pattern))
		rules, err := spamrules.Alone(spamrules.Rule{Field: trait.Field, Pattern: trait.Pattern})
		if err != nil {
			t.Fatal(err)
		}
		if fits, _ := f.Try(rules, candidate); !fits {
			t.Errorf("%q does not fit its article", trait.Pattern)
		}
	}
	return list
}

// What the rules see decides, and not what the header has.
func TestTraits(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		header, body string
		want         []string
	}{
		"all": {
			"From: Joe (now) <joe+7@example.net>\nSubject: Win $1.000 (today)\nInjection-Info: news.example; posting-account=\"joe|x\"; posting-host=\"[2001:db8::1]\"\n",
			"See http://casino.example/?a=1&b=[2] and www.casino.example, or http://casino.example/?a=1&b=[2].\n",
			[]string{
				`address from <joe\+7@example\.net>`, `sender from ^Joe \(now\) <joe\+7@example\.net>$`, `subject subject ^Win \$1\.000 \(today\)$`,
				`link url ^http://casino\.example/\?a=1&b=\[2$`, `link url ^www\.casino\.example$`,
				`account host ^joe\|x$`, `host host ^\[2001:db8::1\]$`,
			},
		},
		"an address alone": {"From: a@example.net\nNNTP-Posting-Host: dial.example\n", "", []string{`sender from ^a@example\.net$`, `subject subject ^Test$`, `host host ^dial\.example$`}},
		"an account alone": {"From: a@example.net\nInjection-Info: news.example; posting-account=joe\n", "", []string{`sender from ^a@example\.net$`, `subject subject ^Test$`, `account host ^joe$`}},
		"encoded, with what nobody sees": {
			"From: =?UTF-8?Q?=3Cgood=40example.org=3E=E2=80=AE?= <evil@example.net>\nSubject: =?UTF-8?Q?a=E2=80=AEb=2E*?=\n", "",
			[]string{`address from <evil@example\.net>`, `sender from ^"<good@example\.org>\x{202E}" <evil@example\.net>$`, `subject subject ^a\x{202E}b\.\*$`},
		},
		"nothing that a rule may have": {"From: a@example.net\nSubject: " + strings.Repeat("a", 2100) + "\n", "", []string{`sender from ^a@example\.net$`}},
	} {
		if got := traitsOf(t, c.header, c.body); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n%q\nwant\n%q", name, got, c.want)
		}
	}
	var links strings.Builder
	for i := range 50 {
		fmt.Fprintf(&links, "http://x.example/%d\n", i)
	}
	if got := traitsOf(t, "", links.String()); len(got) != 2+maxLinks {
		t.Errorf("%d traits of an article with 50 addresses", len(got))
	}
}
