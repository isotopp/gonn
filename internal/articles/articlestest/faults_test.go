package articlestest

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// faultyStore is a SQLite store with a fault put in on purpose. The hooks
// get a second connection to the same file, so that they can do what the
// store itself never would.
type faultyStore struct {
	Store
	db *sql.DB
	// afterFiling runs after each filing, with the error it returned.
	afterFiling func(ctx context.Context, s faultyStore, article Article, err error) error
	// afterClearing runs after references were cleared.
	afterClearing func(ctx context.Context, s faultyStore) error
	// forget replaces PruneHistory.
	forget func(ctx context.Context, s faultyStore, cutoff time.Time) error
}

func (s faultyStore) Record(ctx context.Context, article Article, apply func(Filing) error) error {
	err := s.Store.Record(ctx, article, apply)
	if s.afterFiling != nil {
		if faultErr := s.afterFiling(context.WithoutCancel(ctx), s, article, err); faultErr != nil {
			return faultErr
		}
	}
	return err
}

func (s faultyStore) ClearOverwrittenReferences(ctx context.Context, metabuf string, entries []BufferReference) (int64, error) {
	n, err := s.Store.ClearOverwrittenReferences(ctx, metabuf, entries)
	if err == nil && s.afterClearing != nil {
		err = s.afterClearing(ctx, s)
	}
	return n, err
}

func (s faultyStore) PruneHistory(ctx context.Context, cutoff time.Time) error {
	if s.forget != nil {
		return s.forget(ctx, s, cutoff)
	}
	return s.Store.PruneHistory(ctx, cutoff)
}

func (s faultyStore) Close() error {
	_ = s.db.Close()
	return s.Store.Close()
}

// compareWithFault compares a sound store with one that has the hooks of
// fault.
func compareWithFault(t *testing.T, seed uint64, fault faultyStore, options Options) error {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "faulty.sqlite")
	sound := SQLite("sound", filepath.Join(dir, "sound.sqlite"))
	faulty := SQLite("faulty", path)
	openStore := faulty.Open
	faulty.Open = func(ctx context.Context) (Store, error) {
		store, err := openStore(ctx)
		if err != nil {
			return nil, err
		}
		s := fault
		s.Store = store
		s.db, err = sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)")
		return s, err
	}
	return Compare(t.Context(), seed, sound, faulty, options)
}

// TestFaultsAreFound puts a fault into one of the stores and checks that the
// comparison finds it, names the seed and the step, and finds the same again
// with the same seed. The lost entry and the half filing happen only once in
// a run.
func TestFaultsAreFound(t *testing.T) {
	for _, test := range []struct {
		name string
		// fault returns the hooks for one run.
		fault func() faultyStore
	}{
		{"a reused article number", func() faultyStore {
			// The store derives the next number from the articles it still
			// has, so it forgets a number with its article.
			return faultyStore{afterClearing: func(ctx context.Context, s faultyStore) error {
				_, err := s.db.ExecContext(ctx, `
UPDATE group_number_high_water AS w SET last_number = MAX(1,
	COALESCE((SELECT MAX(article_number) FROM article_groups AS g WHERE g.name = w.name), 1))`)
				return err
			}}
		}},
		{"a lost group entry", func() faultyStore {
			filed := 0
			return faultyStore{afterFiling: func(ctx context.Context, s faultyStore, article Article, err error) error {
				if err != nil || article.Body == nil || len(article.Body.FiledGroups) < 2 {
					return nil
				}
				if filed++; filed != 100 {
					return nil
				}
				_, err = s.db.ExecContext(ctx, `
DELETE FROM article_groups WHERE name = ? AND history_id = (SELECT id FROM history WHERE message_id = ?)`,
					article.Body.FiledGroups[1], article.MessageID)
				return err
			}}
		}},
		{"a filing that stays half done", func() faultyStore {
			failed := 0
			return faultyStore{afterFiling: func(ctx context.Context, s faultyStore, article Article, err error) error {
				if kindOf(err) != refused {
					return nil
				}
				if failed++; failed != 10 {
					return nil
				}
				// The callback refused the filing, but its history stays.
				if err := s.Store.Record(ctx, Article{History: article.History}, func(Filing) error { return nil }); err != nil {
					return fmt.Errorf("leave the history: %w", err)
				}
				return nil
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
func forgetByWeek(margin time.Duration) faultyStore {
	return faultyStore{forget: func(ctx context.Context, s faultyStore, cutoff time.Time) error {
		const week = 7 * 24 * 60 * 60
		end := cutoff.Add(-margin).Unix() / week * week
		_, err := s.db.ExecContext(ctx, `
DELETE FROM history WHERE arrived_at < ? AND id NOT IN (SELECT history_id FROM articles)`, end)
		return err
	}}
}

// TestRemembersLonger checks the one difference that can be allowed: that a
// store which forgets by the week knows an ID for up to eight days longer.
func TestRemembersLonger(t *testing.T) {
	for _, test := range []struct {
		name    string
		store   faultyStore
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

// TestWithoutExpiry runs a store that has no working expiry.
func TestWithoutExpiry(t *testing.T) {
	store := faultyStore{
		afterClearing: func(context.Context, faultyStore) error { return fmt.Errorf("references were cleared") },
		forget:        func(context.Context, faultyStore, time.Time) error { return fmt.Errorf("history was pruned") },
	}
	if err := compareWithFault(t, 1, store, Options{WithoutExpiry: true}); err != nil {
		t.Error(err)
	}
}
