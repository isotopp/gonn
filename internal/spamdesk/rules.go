package spamdesk

import (
	"cmp"
	"errors"
	"fmt"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/isotopp/gonn/internal/articletext"
	"github.com/isotopp/gonn/internal/sitefile"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spamrules"
)

// RuleBook has the operator's rules of the spam filter, which has a copy. It changes them
// and their file.
type RuleBook struct {
	site   string
	filter *spamfilter.Filter
	// lock guards rules and the order of the steps that change them. It is the daemon's
	// mutex, since a reload replaces the rules together with all else.
	lock  sync.Locker
	rules spamrules.Rules
}

// NewRuleBook returns a book without rules for the site in a directory.
func NewRuleBook(site string, filter *spamfilter.Filter, lock sync.Locker) *RuleBook {
	return &RuleBook{site: site, filter: filter, lock: lock}
}

// Rules requires the lock.
func (b *RuleBook) Rules() spamrules.Rules { return b.rules }

// Use requires the lock, or runs before anybody else has the book. It puts rules to use
// that are in the file.
func (b *RuleBook) Use(rules spamrules.Rules) {
	b.rules = rules
	b.filter.PublishRules(rules)
}

// Add requires the lock. It adds a rule, whose parts edit sets, and says what it did.
func (b *RuleBook) Add(name string, edit func(*spamrules.Rule) error) (string, error) {
	if _, found := b.rules.Find(name); found {
		return "", fmt.Errorf("there is a rule %q already; change it with gonn spam rule set", name)
	}
	return b.put("added", spamrules.Rule{Name: name}, edit)
}

// Set requires the lock. It changes the parts of a rule that edit sets, and says what it did.
func (b *RuleBook) Set(name string, edit func(*spamrules.Rule) error) (string, error) {
	place, found := b.rules.Find(name)
	if !found {
		return "", spamrules.NotFound(name)
	}
	return b.put("changed", b.rules.At(place), edit)
}

func (b *RuleBook) put(verb string, rule spamrules.Rule, edit func(*spamrules.Rule) error) (string, error) {
	if err := edit(&rule); err != nil {
		return "", err
	}
	next, err := b.rules.Put(rule)
	if err != nil {
		return "", err
	}
	if err := b.save(next); err != nil {
		return "", err
	}
	place, _ := next.Find(rule.Name)
	rule = next.At(place)
	out := fmt.Sprintf("%s rule %s: %s\n", verb, rule.Name, rule.Action)
	for _, note := range ruleNotes(rule, next.Over(place, time.Now()), next.OnEveryArticle(place)) {
		out += note + "\n"
	}
	return out, nil
}

// ruleNotes says what is allowed in a rule, but may not be meant.
func ruleNotes(rule spamrules.Rule, over, onEveryArticle bool) []string {
	notes := []string{}
	if over {
		notes = append(notes, fmt.Sprintf("its last day, %s, has passed, so it does nothing", rule.Until))
	}
	if onEveryArticle && (rule.Field == spamrules.Body || rule.Field == spamrules.URL) {
		notes = append(notes, "the pattern has no fixed text of three letters or more, so gonn tries it on every article, which takes time")
	}
	return notes
}

// Remove requires the lock. It removes the rules with these names, and says so.
func (b *RuleBook) Remove(names []string) (string, error) {
	if len(names) == 0 {
		return "", errors.New("expected the name of a rule")
	}
	next, err := b.rules.Remove(names)
	if err != nil {
		return "", err
	}
	if err := b.save(next); err != nil {
		return "", err
	}
	var out strings.Builder
	for _, name := range names {
		fmt.Fprintf(&out, "removed rule %s\n", name)
	}
	return out.String(), nil
}

// save writes changed rules and puts them to use. A file that somebody changed since gonn
// read it is left alone.
func (b *RuleBook) save(next spamrules.Rules) error {
	if err := sitefile.CheckLoaded(sitefile.Path(b.site, spamrules.File), func() (bool, error) {
		file, err := spamrules.Load(b.site)
		return file.SameText(b.rules), err
	}); err != nil {
		return err
	}
	if err := next.Save(b.site); err != nil {
		return err
	}
	b.Use(next)
	return nil
}

// named takes the lock for a moment, and returns a rule.
func (b *RuleBook) named(name string) (spamrules.Rule, error) {
	b.lock.Lock()
	defer b.lock.Unlock()
	place, found := b.rules.Find(name)
	if !found {
		return spamrules.Rule{}, spamrules.NotFound(name)
	}
	return b.rules.At(place), nil
}

// RuleList is the reply of gonn spam rule list.
type RuleList struct {
	Rules []listedRule `json:"rules"`
	// ArticlesCut counts the articles since the start that were not tried
	// against all rules.
	ArticlesCut int64 `json:"articles_cut"`
}

type listedRule struct {
	spamrules.Rule
	// Over says that the last day has passed.
	Over bool  `json:"over"`
	Hits int64 `json:"hits"`
	// LastHit is null without a hit.
	LastHit *time.Time `json:"last_hit"`
}

// List takes the lock for a moment. It returns the rules with their hits.
func (b *RuleBook) List() RuleList {
	b.lock.Lock()
	rules, counted := b.rules, b.filter.RuleHits()
	b.lock.Unlock()
	list := RuleList{Rules: make([]listedRule, rules.Len()), ArticlesCut: b.filter.RulesCut()}
	now := time.Now()
	for i := range list.Rules {
		list.Rules[i] = listedRule{Rule: rules.At(i), Over: rules.Over(i, now)}
	}
	for _, hits := range counted {
		if place, found := rules.Find(hits.Name); found {
			last := hits.Last.UTC()
			list.Rules[place].Hits, list.Rules[place].LastHit = hits.Hits, &last
		}
	}
	return list
}

// Text lists the rules in aligned columns, in the order of the file.
func (l RuleList) Text() string {
	var out strings.Builder
	if len(l.Rules) == 0 {
		out.WriteString("there are no rules\n")
	} else {
		w := tabwriter.NewWriter(&out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "NAME\tACTION\tHITS\tLAST HIT\tUNTIL\tGROUPS\tFIELD\tPATTERN\tCOMMENT")
		for _, rule := range l.Rules {
			last, until := "never", cmp.Or(string(rule.Until), "-")
			if rule.LastHit != nil {
				last = rule.LastHit.Local().Format("2006-01-02 15:04")
			}
			if rule.Over {
				until += " (over)"
			}
			fmt.Fprintf(w, "%s\t%s\t%d\t%s\t%s\t%s\t%s\t%s\t%s\n", rule.Name, rule.Action, rule.Hits, last, until,
				articletext.SafeLine(cmp.Or(rule.Groups, "-"), spamrules.MaxPattern), rule.Field,
				articletext.SafeLine(rule.Pattern, spamrules.MaxPattern), articletext.SafeLine(rule.Comment, spamrules.MaxPattern))
		}
		_ = w.Flush()
	}
	if l.ArticlesCut > 0 {
		fmt.Fprintf(&out, "articles since the start that were not tried against all rules, to save time: %d\n", l.ArticlesCut)
	}
	return trimLines(out.String())
}
