package spamdesk

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spamrules"
)

// A change is in the file and in use, or in neither.
func TestARuleBookChangesTheRules(t *testing.T) {
	t.Parallel()
	site := t.TempDir()
	book := NewRuleBook(site, spamfilter.New(spamfilter.DefaultSettings()), &sync.Mutex{})
	none := func(*spamrules.Rule) error { return nil }
	pattern := func(text string) func(*spamrules.Rule) error {
		return func(rule *spamrules.Rule) error {
			rule.Field, rule.Pattern, rule.Action = "body", text, spamrules.Report
			return nil
		}
	}
	expect := func(want string) {
		t.Helper()
		var got []string
		for _, rule := range book.List().Rules {
			got = append(got, rule.Name+" "+rule.Pattern)
		}
		if said := strings.Join(got, ", "); said != want {
			t.Errorf("the rules are %q; want %q", said, want)
		}
		if file, err := spamrules.Load(site); err != nil || !file.SameText(book.Rules()) {
			t.Errorf("the file has other rules (%v)", err)
		}
	}
	if said, err := book.Add("casino", pattern("casino")); err != nil || !strings.HasPrefix(said, "added rule casino: report\n") {
		t.Fatalf("%q, %v", said, err)
	}
	if said, err := book.Set("casino", pattern("roulette")); err != nil || !strings.HasPrefix(said, "changed rule casino: report\n") {
		t.Errorf("%q, %v", said, err)
	}
	expect("casino roulette")
	stop := errors.New("no")
	for name, try := range map[string]func() (string, error){
		"added twice":    func() (string, error) { return book.Add("casino", pattern("x")) },
		"set, not there": func() (string, error) { return book.Set("other", none) },
		"a bad pattern":  func() (string, error) { return book.Set("casino", pattern("(")) },
		"a bad edit":     func() (string, error) { return book.Set("casino", func(*spamrules.Rule) error { return stop }) },
		"remove nothing": func() (string, error) { return book.Remove(nil) },
		"not there":      func() (string, error) { return book.Remove([]string{"casino", "other"}) },
	} {
		if said, err := try(); err == nil {
			t.Errorf("%s: %q", name, said)
		}
	}
	expect("casino roulette")
	if said, err := book.Remove([]string{"casino"}); err != nil || said != "removed rule casino\n" {
		t.Errorf("%q, %v", said, err)
	}
	expect("")
}

// The operator's own changes to the file are not lost.
func TestARuleBookLeavesAChangedFileAlone(t *testing.T) {
	t.Parallel()
	site := t.TempDir()
	book := NewRuleBook(site, spamfilter.New(spamfilter.DefaultSettings()), &sync.Mutex{})
	path := filepath.Join(site, spamrules.File)
	const text = "rules:\n- {name: mine, field: subject, pattern: one, action: report}\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if said, err := book.Add("casino", func(rule *spamrules.Rule) error {
		rule.Field, rule.Pattern, rule.Action = "body", "casino", spamrules.Report
		return nil
	}); err == nil {
		t.Errorf("%q", said)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != text || book.Rules().Len() != 0 {
		t.Errorf("the file is %q (%v), and there are %d rules", got, err, book.Rules().Len())
	}
}
