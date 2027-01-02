// Package spamrules holds the operator's own rules for the spam filter: the file
// in the site directory, and the search for the rules that an article fits.
//
// A pattern is a regular expression of Go, which takes linear time. That alone is
// not enough: a thousand of them, one after the other over each body, would take
// longer than gonn has for an article. So one pass over a text finds the rules
// whose fixed parts are in it, and only these are tried (literals.go). What an
// article can cost in all has limits (maxWork, maxGroupWork).
package spamrules

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/sitefile"
)

const (
	// File is the file in the site directory that holds the rules.
	File = "spam-rules.yaml"
	// MaxRules is how many rules there are at most.
	MaxRules = 1000
	// MaxPattern is the longest pattern in bytes, and maxProgram the largest one
	// in instructions, once it is compiled.
	MaxPattern = 2000
	maxProgram = 1000
	// maxName and maxComment are lengths in bytes.
	maxName    = 64
	maxComment = 500
	// maxBytes bounds the file.
	maxBytes = 4 << 20

	what = "file of the spam rules"
)

// header begins a file that gonn makes.
const header = `# The rules of the spam filter. "gonn spam rule" lists and changes them.
# After a change by hand, run "gonn reload".
`

// Field is the part of an article that a rule looks at.
type Field string

const (
	From    Field = "from"
	Subject Field = "subject"
	Body    Field = "body"
	// URL has the addresses that the body links to, one on a line.
	URL Field = "url"
	// Host has the account and the host of the poster, one on a line, as far
	// as the injecting site names them.
	Host Field = "host"
	Path Field = "path"
)

// fields are all fields, those first that take the least time to get.
var fields = [maxFields]Field{Path, Host, From, Subject, Body, URL}

const maxFields = 6

// Action is what a rule does with an article that it fits.
type Action string

const (
	Report Action = "report"
	Drop   Action = "drop"
	// Accept lets the article through, whatever else the filter would find.
	Accept Action = "accept"
)

// Rule is a rule as the file has it.
type Rule struct {
	Name    string `yaml:"name" json:"name"`
	Field   Field  `yaml:"field" json:"field"`
	Pattern string `yaml:"pattern" json:"pattern"`
	Action  Action `yaml:"action" json:"action"`
	// Groups is a group pattern (groups.Compile). The rule is for the articles
	// that name at least one group which it selects. Without it, the rule is
	// for all articles.
	Groups  string `yaml:"groups,omitempty" json:"groups"`
	Comment string `yaml:"comment,omitempty" json:"comment"`
	// Until is the last day on which the rule works.
	Until Date `yaml:"until,omitempty" json:"until"`
}

// Finds says in one text which articles the rule fits. Two rules with the same
// text find the same articles.
func (r Rule) Finds() string {
	return string(r.Field) + "\n" + r.Groups + "\n" + r.Pattern
}

// Date is a day such as 2027-01-31, in the time zone of the site, or empty.
type Date string

// MarshalYAML writes a date as people do, without quotes.
func (d Date) MarshalYAML() (any, error) {
	if _, err := d.end(); err != nil {
		return string(d), nil // Parse refuses it.
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!timestamp", Value: string(d)}, nil
}

// end returns when the day is over, or the zero time without a date.
func (d Date) end() (time.Time, error) {
	if d == "" {
		return time.Time{}, nil
	}
	day, err := time.ParseInLocation(time.DateOnly, string(d), time.Local)
	if err != nil {
		return time.Time{}, fmt.Errorf("until must be a day such as 2027-01-31, not %q", string(d))
	}
	return day.AddDate(0, 0, 1), nil
}

// Rules are the rules of a site. The zero Rules has none. Rules do not change: Put
// and Remove return new ones.
type Rules struct {
	// text is the file, with the comments of the operator.
	text  string
	rules []*rule
	search
}

// contents is what the file has.
type contents struct {
	Rules []Rule `yaml:"rules"`
}

// Parse reads the file. An error names the rule.
func Parse(data []byte) (Rules, error) {
	if len(data) > maxBytes {
		return Rules{}, fmt.Errorf("the %s is larger than %d MiB", what, maxBytes>>20)
	}
	var file contents
	decoder := yaml.NewDecoder(strings.NewReader(string(data)))
	decoder.KnownFields(true)
	if err := decoder.Decode(&file); err != nil && len(strings.TrimSpace(string(data))) > 0 && !onlyComments(data) {
		return Rules{}, err
	}
	if len(file.Rules) > MaxRules {
		return Rules{}, fmt.Errorf("there are %d rules, and at most %d are allowed", len(file.Rules), MaxRules)
	}
	rules := Rules{text: string(data)}
	names := make(map[string]bool, len(file.Rules))
	for i, entry := range file.Rules {
		compiled, err := compile(entry)
		if err != nil {
			if entry.Name == "" {
				return Rules{}, fmt.Errorf("rule %d: %w", i+1, err)
			}
			return Rules{}, fmt.Errorf("rule %q: %w", entry.Name, err)
		}
		if names[entry.Name] {
			return Rules{}, fmt.Errorf("rule %q is there twice", entry.Name)
		}
		names[entry.Name] = true
		rules.rules = append(rules.rules, compiled)
	}
	rules.search = newSearch(rules.rules)
	return rules, nil
}

// onlyComments reports whether a file has nothing but comments and blank lines.
func onlyComments(data []byte) bool {
	for line := range strings.Lines(string(data)) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			return false
		}
	}
	return true
}

// Alone returns rules that have only this one, to try what it finds. It has no last
// day then, only reports, and needs no name.
func Alone(entry Rule) (Rules, error) {
	entry.Name, entry.Action, entry.Until = cmp.Or(entry.Name, "tried"), Report, ""
	compiled, err := compile(entry)
	if err != nil {
		return Rules{}, err
	}
	rules := Rules{rules: []*rule{compiled}}
	rules.search = newSearch(rules.rules)
	return rules, nil
}

// Load reads the rules in the site directory. Without the file there are none.
func Load(site string) (Rules, error) {
	path := filepath.Join(site, File)
	data, found, err := sitefile.ReadText(path, what, maxBytes)
	if err != nil || !found {
		return Rules{}, err
	}
	rules, err := Parse(data)
	if err != nil {
		return Rules{}, fmt.Errorf("%s: %w", path, err)
	}
	return rules, nil
}

// Save writes the rules to the site directory.
func (r Rules) Save(site string) error {
	return sitefile.ReplaceFile(filepath.Join(site, File), []byte(r.text))
}

// SameText reports whether both have the same file, comments included.
func (r Rules) SameText(other Rules) bool { return r.text == other.text }

// Len returns the number of rules.
func (r Rules) Len() int { return len(r.rules) }

// At returns the rule at place i, in the order of the file.
func (r Rules) At(i int) Rule { return r.rules[i].Rule }

// Over reports whether the last day of the rule at place i has passed.
func (r Rules) Over(i int, now time.Time) bool { return r.rules[i].over(now) }

// OnEveryArticle reports whether the rule at place i has to be tried on every
// article, because its pattern has no fixed text to look for first.
func (r Rules) OnEveryArticle(i int) bool { return r.rules[i].literals == nil }

// Find returns the place of a rule.
func (r Rules) Find(name string) (place int, found bool) {
	place = slices.IndexFunc(r.rules, func(rule *rule) bool { return rule.Name == name })
	return place, place >= 0
}

// Put returns the rules with one more at the end, or with this one in place of
// that with its name.
func (r Rules) Put(changed Rule) (Rules, error) {
	list := r.list()
	if place, found := r.Find(changed.Name); found {
		list[place] = changed
	} else {
		list = append(list, changed)
	}
	return r.with(list)
}

// Remove returns the rules without those named. All must be there.
func (r Rules) Remove(names []string) (Rules, error) {
	for _, name := range names {
		if _, found := r.Find(name); !found {
			return r, NotFound(name)
		}
	}
	return r.with(slices.DeleteFunc(r.list(), func(rule Rule) bool { return slices.Contains(names, rule.Name) }))
}

// NotFound is the error for a name that no rule has.
func NotFound(name string) error { return fmt.Errorf("there is no rule %q", name) }

func (r Rules) list() []Rule {
	list := make([]Rule, len(r.rules), len(r.rules)+1)
	for i, rule := range r.rules {
		list[i] = rule.Rule
	}
	return list
}

// with returns the rules in list, in the file of r with its comments.
func (r Rules) with(list []Rule) (Rules, error) {
	text := r.text
	if text == "" {
		text = header
	}
	merged, err := sitefile.MergeYAML([]byte(text), contents{list})
	if err != nil {
		return r, err
	}
	next, err := Parse(merged)
	if err != nil {
		return r, err
	}
	return next, nil
}

// rule is a rule made ready.
type rule struct {
	Rule
	pattern *regexp.Regexp
	// size is the number of instructions of pattern.
	size int
	// literals are texts, folded, of which every text that fits has one. It is
	// nil if there are none that help. If exact is true, a text with one of them
	// fits, and pattern is not needed.
	literals []string
	exact    bool
	// groups counts only if Groups is not empty.
	groups groups.Policy
	// scope is the place of groups among those of all rules, and fieldAt that of
	// the field among those that the rules look at.
	scope, fieldAt int
	// end is when the last day is over, or zero.
	end time.Time
}

func (r *rule) over(now time.Time) bool { return !r.end.IsZero() && !now.Before(r.end) }

// parts are the parts of a rule in the order in which they are checked. Each check makes
// ready what the rule needs of it.
var parts = []struct {
	name  string
	check func(*rule) error
}{
	{"name", func(r *rule) error { return checkName(r.Name) }},
	{"field", func(r *rule) error {
		if !slices.Contains(fields[:], r.Field) {
			return fmt.Errorf("the field must be from, subject, body, url, host or path, not %q", string(r.Field))
		}
		return nil
	}},
	{"action", func(r *rule) error {
		if r.Action = cmp.Or(r.Action, Report); !slices.Contains([]Action{Report, Drop, Accept}, r.Action) {
			return fmt.Errorf("the action must be report, drop or accept, not %q", string(r.Action))
		}
		return nil
	}},
	{"comment", func(r *rule) error { return checkText("comment", r.Comment, maxComment) }},
	{"until", func(r *rule) (err error) {
		r.end, err = r.Until.end()
		return err
	}},
	{"groups", func(r *rule) (err error) {
		if r.Groups == "" {
			return nil
		}
		if r.groups, err = groups.Compile(r.Groups); err != nil {
			return fmt.Errorf("the groups must be a group pattern: %w", err)
		}
		return nil
	}},
	{"pattern", (*rule).compilePattern},
}

// compile checks a rule. The error is about the first part that is wrong.
func compile(entry Rule) (*rule, error) {
	compiled := &rule{Rule: entry}
	for _, part := range parts {
		if err := part.check(compiled); err != nil {
			return nil, err
		}
	}
	return compiled, nil
}

// checkName takes names that need no quotes in a shell, a file or a metric.
func checkName(name string) error {
	if name == "" {
		return errors.New("it needs a name")
	}
	for _, c := range []byte(name) {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			return errors.New("a name has only letters of ASCII, digits, and the characters - _ .")
		}
	}
	if len(name) > maxName || name[0] == '-' {
		return fmt.Errorf("a name has at most %d characters, and does not begin with -", maxName)
	}
	return nil
}

func checkText(name, text string, size int) error {
	if len(text) > size {
		return fmt.Errorf("the %s has more than %d bytes", name, size)
	}
	if !utf8.ValidString(text) {
		return fmt.Errorf("the %s is not valid UTF-8", name)
	}
	if strings.ContainsFunc(text, unicode.IsControl) {
		return fmt.Errorf("the %s has a control character", name)
	}
	return nil
}
