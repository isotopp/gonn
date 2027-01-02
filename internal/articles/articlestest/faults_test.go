package articlestest

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/articles"
)

// faultyModel is a model with a fault put in on purpose.
type faultyModel struct {
	*model
	// afterFiling runs after each filing, with the error it returned.
	afterFiling func(m *model, article Article, err error)
	// afterClearing runs after references were cleared.
	afterClearing func(m *model)
	// forget replaces PruneHistory.
	forget func(m *model, cutoff time.Time)
}

func (f faultyModel) Record(ctx context.Context, article Article, apply func(Filing) error) error {
	err := f.model.Record(ctx, article, apply)
	if f.afterFiling != nil {
		f.afterFiling(f.model, article, err)
	}
	return err
}

func (f faultyModel) ClearOverwrittenReferences(ctx context.Context, metabuf string, references []BufferReference) (int64, error) {
	n, err := f.model.ClearOverwrittenReferences(ctx, metabuf, references)
	if f.afterClearing != nil {
		f.afterClearing(f.model)
	}
	return n, err
}

func (f faultyModel) PruneHistory(ctx context.Context, cutoff time.Time) error {
	if f.forget != nil {
		f.forget(f.model, cutoff)
		return nil
	}
	return f.model.PruneHistory(ctx, cutoff)
}

// compareWithFault compares a sound model with one that has the hooks of
// fault.
func compareWithFault(t *testing.T, seed uint64, fault faultyModel, options Options) error {
	t.Helper()
	fault.model = newModel()
	faulty := Side{Name: "faulty", Open: func(context.Context) (Store, error) { return fault, nil }}
	return Compare(t.Context(), seed, Model(), faulty, options)
}

// TestFaultsAreFound puts a fault into one of the sides and checks that the
// comparison finds it, names the seed and the step, and finds the same again
// with the same seed. The lost entry and the half filing happen only once in
// a run.
func TestFaultsAreFound(t *testing.T) {
	for _, test := range []struct {
		name string
		// fault returns the hooks for one run.
		fault func() faultyModel
	}{
		{"a reused article number", func() faultyModel {
			// The store derives the next number from the articles it still
			// has, so it forgets a number with its article.
			return faultyModel{afterClearing: func(m *model) {
				for name := range m.marks {
					m.marks[name] = 1
				}
				for _, e := range m.entries {
					if e.body == nil {
						continue
					}
					for _, group := range e.body.groups {
						m.marks[group.Group] = max(m.marks[group.Group], group.Number)
					}
				}
			}}
		}},
		{"a lost group entry", func() faultyModel {
			filed := 0
			return faultyModel{afterFiling: func(m *model, article Article, err error) {
				if err != nil || article.Body == nil || len(article.Body.FiledGroups) < 2 {
					return
				}
				if filed++; filed == 100 {
					body := m.find(article.MessageID).body
					body.groups = slices.DeleteFunc(body.groups, func(group articles.GroupMembership) bool {
						return group.Group == article.Body.FiledGroups[1]
					})
				}
			}}
		}},
		{"a filing that stays half done", func() faultyModel {
			failed := 0
			return faultyModel{afterFiling: func(m *model, article Article, err error) {
				if kindOf(err) != refused {
					return
				}
				// The callback refused the filing, but its history stays.
				if failed++; failed == 10 {
					m.lastID++
					m.entries = append(m.entries, &entry{History: article.History, id: m.lastID})
				}
			}}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			for seed := range uint64(3) {
				err := compareWithFault(t, seed, test.fault(), Options{})
				if err == nil {
					t.Fatalf("seed %d: the fault was not found", seed)
				}
				t.Log(err)
				if !strings.HasPrefix(err.Error(), fmt.Sprintf("seed %d, step ", seed)) {
					t.Errorf("the report does not start with the seed and the step: %v", err)
				}
				if again := compareWithFault(t, seed, test.fault(), Options{}); again == nil || again.Error() != err.Error() {
					t.Errorf("seed %d: first %v, then %v", seed, err, again)
				}
			}
		})
	}
}

// forgetByWeek returns a fault that forgets history a week of arrival at a
// time, once the week ended longer ago than the cutoff and margin.
func forgetByWeek(margin time.Duration) faultyModel {
	return faultyModel{forget: func(m *model, cutoff time.Time) {
		const week = 7 * 24 * 60 * 60
		end := cutoff.Add(-margin).Unix() / week * week
		m.forget(func(e *entry) bool { return e.ArrivedAt.Unix() < end })
	}}
}

// TestRemembersLonger checks the one difference that can be allowed: that a
// store which forgets by the week knows an ID for up to eight days longer.
func TestRemembersLonger(t *testing.T) {
	for _, test := range []struct {
		name    string
		store   faultyModel
		options Options
		differs bool
	}{
		{"by the week, allowed", forgetByWeek(maxDateAhead), Options{RemembersLonger: true}, false},
		{"by the week, not allowed", forgetByWeek(maxDateAhead), Options{}, true},
		{"a week too late", forgetByWeek(maxDateAhead + 7*day), Options{RemembersLonger: true}, true},
		// An article dated a day ahead would be forgotten a day too soon.
		{"a day too soon", forgetByWeek(0), Options{RemembersLonger: true}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var found error
			for seed := range uint64(5) {
				if found = compareWithFault(t, seed, test.store, test.options); found != nil {
					break
				}
			}
			if (found != nil) != test.differs {
				t.Errorf("found a difference: %v, want %v: %v", found != nil, test.differs, found)
			}
		})
	}
}
