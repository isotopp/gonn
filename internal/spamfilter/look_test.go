package spamfilter

import (
	"reflect"
	"testing"

	"github.com/isotopp/gonn/internal/spamrules"
)

// Look says what Check says next, and changes no count, neither of a check nor of a
// rule.
func TestLookChangesNothing(t *testing.T) {
	f := ruled(t, spamrules.Rule{Name: "watches", Field: spamrules.Body, Pattern: "watches", Action: spamrules.Report})
	settings := DefaultSettings()
	settings.BodyLimit, settings.SenderLimit, settings.HostLimit = 2, 2, 2
	f.Publish(settings)
	candidate := post{body: words, headers: account, date: noon}.article(t)
	state := func() (all []any) {
		for _, table := range f.tables() {
			all = append(all, table.keys.Load(), table.evicted.Load())
			for i := range table.sets {
				if table.sets[i].places != ([ways]place{}) {
					all = append(all, table.sets[i].places)
				}
			}
		}
		return append(all, f.RuleHits())
	}
	for round := range 4 {
		before := state()
		looked := f.Look(candidate)
		if after := state(); !reflect.DeepEqual(after, before) {
			t.Fatalf("round %d: Look changed the counts from\n%v to\n%v", round, before, after)
		}
		checked := f.Check(candidate)
		checked.undo = nil
		if !reflect.DeepEqual(looked, checked) {
			t.Errorf("round %d: Look says %+v, and Check %+v", round, looked, checked)
		}
		if want := 1 + 3*(round/2); len(checked.Hits) != want { // From the third on, all checks hit.
			t.Errorf("round %d: %+v; want %d hits", round, checked.Hits, want)
		}
	}
	if hits := f.RuleHits(); len(hits) != 1 || hits[0].Hits != 4 {
		t.Errorf("hits of the rules: %+v", hits)
	}
}

// Articles that count together have the same key, others do not, and a check that
// counts no articles has none.
func TestKeysOfHits(t *testing.T) {
	settings := countless()
	settings.CrosspostLimit = 1
	settings.Sender, settings.SenderLimit = Report, 1
	f := New(settings)
	key := func(subject string) string {
		t.Helper()
		p := post{subject: subject, body: words, date: noon}
		f.Check(p.article(t))
		hits := f.Check(p.article(t)).Hits
		if len(hits) != 1 || hits[0].Key == "" {
			t.Fatalf("%+v", hits)
		}
		return hits[0].Key
	}
	if a, b, c := key("a"), key("b"), key("a"); a == b || a != c {
		t.Errorf("keys %x, %x, %x", a, b, c)
	}
	if hits := f.Check(posted(t, manyGroups(2), "")).Hits; len(hits) != 1 || hits[0].Key != "" {
		t.Errorf("crosspost: %+v", hits)
	}
}
