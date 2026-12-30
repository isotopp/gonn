package spamfilter

import (
	"context"
	"crypto/rand"
	"iter"
	"time"
)

// Store keeps the counts of the checks over a restart: *metadata.Store
// implements it.
type Store interface {
	// SpamCountsKey returns the secret in the keys, which stays the same.
	SpamCountsKey(ctx context.Context) ([]byte, error)
	// SpamCounts calls add for each stored part of the counts of a check.
	SpamCounts(ctx context.Context, check string, add func(counts []byte)) error
	// ChangeSpamCounts stores the parts of the counts of a check by their number,
	// and deletes those that are empty.
	ChangeSpamCounts(ctx context.Context, check string, changed map[int][]byte) error
}

// Open makes a filter with valid settings and the counts in the store. If they
// cannot be read, the filter counts all the same but never saves, so that it does
// not replace what is stored. now is the time.
func Open(ctx context.Context, settings Settings, store Store, now time.Time) (*Filter, error) {
	f := New(settings)
	secret, err := store.SpamCountsKey(ctx)
	if err != nil {
		return f, err
	}
	for check, table := range f.tables() {
		if err := store.SpamCounts(ctx, string(check), func(counts []byte) { table.load(counts, now) }); err != nil {
			return New(settings), err
		}
	}
	f.key, f.store = secret, store
	return f, nil
}

// Save writes the counts that have changed since the last call. It holds no lock
// that Check waits for while it writes. What it could not write it tries again
// the next time.
func (f *Filter) Save(ctx context.Context, now time.Time) error {
	if f.store == nil {
		return nil
	}
	f.saving.Lock()
	defer f.saving.Unlock()
	for check, table := range f.tables() {
		changed := table.unsaved(now)
		if len(changed) == 0 {
			continue
		}
		if err := f.store.ChangeSpamCounts(ctx, string(check), changed); err != nil {
			table.notSaved(changed)
			return err
		}
	}
	return nil
}

// TableStats says how full the table of a check is.
type TableStats struct {
	Check Check
	// Keys is the number of keys, at most MaxKeys. Those that are quiet leave the
	// table with the next Save after their time.
	Keys int64
	// Evicted is how many keys lost their place since the start although their
	// count had not run out.
	Evicted int64
}

// Tables returns the state of the tables, in the order of the checks.
func (f *Filter) Tables() []TableStats {
	var list []TableStats
	for check, table := range f.tables() {
		list = append(list, TableStats{Check: check, Keys: table.keys.Load(), Evicted: table.evicted.Load()})
	}
	return list
}

// tables yields the checks that count, with their tables.
func (f *Filter) tables() iter.Seq2[Check, *table] {
	return func(yield func(Check, *table) bool) {
		_ = yield(Body, f.body) && yield(Sender, f.sender) && yield(Host, f.host)
	}
}

func newSecret() []byte {
	secret := make([]byte, 32)
	_, _ = rand.Read(secret) // It never fails.
	return secret
}
