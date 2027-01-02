package spamfilter

import (
	"testing"

	"github.com/isotopp/gonn/internal/spamrules"
)

// A try finds what a rule in use finds, whatever its action and its last day, and
// changes nothing.
func TestTryIsWhatTheFilterDoes(t *testing.T) {
	bot := spamrules.Rule{Name: "bot", Field: spamrules.From, Pattern: "bot@", Action: spamrules.Accept}
	f := ruled(t, bot)
	casino := spamrules.Rule{Name: "casino", Field: spamrules.Body, Pattern: "casino", Action: spamrules.Drop, Until: "2020-01-31"}
	rules, err := spamrules.Alone(casino)
	if err != nil {
		t.Fatal(err)
	}
	hit := written(t, "From: bot@x.example\n", "Our casino\n")
	other := written(t, "From: bot@x.example\n", "Our garden\n")
	try := func(when string, article Article, wantFits, wantExempt bool) {
		t.Helper()
		if fits, exempt := f.Try(rules, article); fits != wantFits || exempt != wantExempt {
			t.Errorf("%s: fits %v, exempt %v; want %v, %v", when, fits, exempt, wantFits, wantExempt)
		}
		explained, exempt := f.Explain(rules, article)
		if exempt != wantExempt || !exempt && (explained.Found && explained.InGroups) != wantFits {
			t.Errorf("%s: explained as %+v, exempt %v", when, explained, exempt)
		}
		if explained.Found && string(explained.Text[explained.Start:explained.End]) != "casino" {
			t.Errorf("%s: %+v is at another place", when, explained)
		}
	}
	try("a hit, although an accept rule is in use", hit, true, false)
	try("another article", other, false, false)
	hit.Moderated = true
	try("a moderated group", hit, false, true)
	settings := DefaultSettings()
	settings.ExemptModerated = false
	f.Publish(settings)
	try("a moderated group that is not exempt", hit, true, false)

	if hits := f.RuleHits(); len(hits) != 0 {
		t.Errorf("the tries counted hits of rules: %+v", hits)
	}
	for _, table := range f.tables() {
		if keys := table.keys.Load(); keys != 0 {
			t.Errorf("the tries counted %d keys", keys)
		}
	}
}
