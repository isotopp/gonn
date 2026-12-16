package articlestest

import (
	"context"
	"time"

	"gonn/internal/metadata"
)

// pruneBatch is how many entries the SQLite store deletes at a time.
const pruneBatch = 256

// SQLite is the side of the comparison that keeps its articles in the SQLite
// file at path.
func SQLite(name, path string) Side {
	return Side{Name: name, Open: func(ctx context.Context) (Store, error) {
		store, err := metadata.Open(ctx, path)
		if err != nil {
			return nil, err
		}
		return sqliteStore{store}, nil
	}}
}

// sqliteStore gives a metadata.Store the signatures of Store.
type sqliteStore struct {
	*metadata.Store
}

func (s sqliteStore) Record(ctx context.Context, article Article, apply func(Filing) error) error {
	return s.Store.Record(ctx, article, "", func(filing *metadata.Filing) error { return apply(filing) })
}

func (s sqliteStore) PruneHistory(ctx context.Context, cutoff time.Time) error {
	for {
		removed, err := s.PruneAbsentHistory(ctx, cutoff, pruneBatch)
		if err != nil || removed < pruneBatch {
			return err
		}
	}
}

func (s sqliteStore) PruneOwnedPosts(ctx context.Context, now time.Time) (int64, error) {
	var total int64
	for {
		removed, err := s.Store.PruneOwnedPosts(ctx, now, pruneBatch)
		total += removed
		if err != nil || removed < pruneBatch {
			return total, err
		}
	}
}
