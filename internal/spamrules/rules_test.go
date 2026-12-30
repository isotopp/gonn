package spamrules

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const file = `# mine
rules:
  # the casino people
  - name: casino
    field: subject
    pattern: casino|roulette # both
    action: drop
  - name: bot
    field: from
    pattern: 'bot@example\.net'
    action: accept
    groups: local.*
    until: 2027-01-31
`

func parse(t testing.TB, text string) Rules {
	t.Helper()
	rules, err := Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

func TestChangesKeepTheFile(t *testing.T) {
	site := t.TempDir()
	rules := parse(t, file)
	next, err := rules.Put(Rule{Name: "path", Field: Path, Pattern: `!bad\.example!`, Comment: "no: more", Until: "2027-02-01"})
	if err != nil {
		t.Fatal(err)
	}
	place, _ := next.Find("casino")
	changed := next.At(place)
	changed.Action = Report
	if next, err = next.Put(changed); err != nil {
		t.Fatal(err)
	}
	if err := next.Save(site); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(file, "action: drop", "action: report", 1) + `  - name: path
    field: path
    pattern: '!bad\.example!'
    action: report
    comment: 'no: more'
    until: 2027-02-01
`
	if got, _ := os.ReadFile(filepath.Join(site, File)); string(got) != want {
		t.Errorf("the file is\n%s\nwant\n%s", got, want)
	}
	loaded, err := Load(site)
	if err != nil || !loaded.SameText(next) || loaded.SameText(rules) || loaded.Len() != 3 {
		t.Errorf("loaded %d rules, %v", loaded.Len(), err)
	}
	if next, err = loaded.Remove([]string{"casino", "path"}); err != nil || next.Len() != 1 || !strings.HasPrefix(next.text, "# mine\n") {
		t.Errorf("after removing: %v\n%s", err, next.text)
	}
	if _, err := loaded.Remove([]string{"bot", "other"}); err == nil || !strings.Contains(err.Error(), `no rule "other"`) {
		t.Errorf("removing a missing rule: %v", err)
	}
	if next, err = next.Remove([]string{"bot"}); err != nil || next.Len() != 0 {
		t.Errorf("without rules: %v\n%s", err, next.text)
	}
}

func TestAFileWithoutRules(t *testing.T) {
	if rules, err := Load(t.TempDir()); err != nil || rules.Len() != 0 {
		t.Errorf("no file: %v", err)
	}
	for _, text := range []string{"", "\n", "# only this\n", "rules:\n", "rules: []\n"} {
		rules := parse(t, text)
		next, err := rules.Put(Rule{Name: "a", Field: Body, Pattern: "abc"})
		if err != nil || next.Len() != 1 || next.At(0).Action != Report || strings.Contains(text, "#") != strings.HasPrefix(next.text, "# only this\n") {
			t.Errorf("%q: %v\n%s", text, err, next.text)
		}
	}
}

func TestInvalidRules(t *testing.T) {
	good := Rule{Name: "good", Field: Body, Pattern: "abc"}
	for want, change := range map[string]func(*Rule){
		"needs a name":                func(r *Rule) { r.Name = "" },
		"only letters":                func(r *Rule) { r.Name = "a b" },
		"at most 64 characters":       func(r *Rule) { r.Name = strings.Repeat("a", 65) },
		"field must be from, subject": func(r *Rule) { r.Field = "to" },
		"action must be report":       func(r *Rule) { r.Action = "off" },
		"needs a pattern":             func(r *Rule) { r.Pattern = "" },
		"missing closing )":           func(r *Rule) { r.Pattern = "a(b" },
		"unexpected )":                func(r *Rule) { r.Pattern = "a)|(b" },
		"invalid or unsupported Perl": func(r *Rule) { r.Pattern = `(?=a)` },
		"too large":                   func(r *Rule) { r.Pattern = "[a-z]{1000}x" },
		"fits an empty text":          func(r *Rule) { r.Pattern = "(casino)?" },
		"more than 2000 bytes":        func(r *Rule) { r.Pattern = strings.Repeat("a", 2001) },
		"pattern has a control":       func(r *Rule) { r.Pattern = "a\x1b[2Jb" },
		"comment has a control":       func(r *Rule) { r.Comment = "a\nb" },
		"must be a group pattern":     func(r *Rule) { r.Groups = "a..b" },
		"until must be a day":         func(r *Rule) { r.Until = "tomorrow" },
	} {
		rule := good
		change(&rule)
		_, err := Rules{}.Put(rule)
		name := `rule "` + rule.Name + `": `
		if rule.Name == "" {
			name = "rule 1: "
		}
		if err == nil || !strings.Contains(err.Error(), want) || !strings.HasPrefix(err.Error(), name) {
			t.Errorf("%v; want %q", err, want)
		}
	}
	for want, text := range map[string]string{
		"there twice":            "rules:\n  - {name: a, field: body, pattern: abc}\n  - {name: a, field: body, pattern: abc}\n",
		"field patern not found": "rules:\n  - {name: a, field: body, patern: abc}\n",
		"at most 1000":           "rules:\n" + strings.Repeat("  - {name: a, field: body, pattern: abc}\n", MaxRules+1),
	} {
		if _, err := Parse([]byte(text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v; want %q", err, want)
		}
	}
}

func TestUntil(t *testing.T) {
	rules := parse(t, file)
	last := time.Date(2027, 1, 31, 23, 59, 59, 0, time.Local)
	for at, over := range map[time.Time]bool{last: false, last.Add(time.Second): true} {
		found := rules.Search(Article{Groups: []string{"local.a"}, Arrived: at, Text: func(Field) string { return "bot@example.net" }})
		if rules.Over(1, at) != over || len(found.Rules) == 0 != over {
			t.Errorf("at %s: over %t, found %v", at, rules.Over(1, at), found)
		}
	}
}
