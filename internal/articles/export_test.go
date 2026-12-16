package articles

import (
	"context"

	"github.com/cockroachdb/pebble/v2/vfs"
)

// OpenOn is Open on a simulated disk.
func OpenOn(ctx context.Context, disk vfs.FS, path string, options Options) (*Store, error) {
	return open(ctx, disk, path, options)
}

// RecentCommits is how many commits a filing can wait before it is searched
// for again.
const RecentCommits = recentCommits

// Compact writes what is in memory to a table, and then rewrites the tables.
func (s *Store) Compact(ctx context.Context) error {
	if err := s.db.Flush(); err != nil {
		return err
	}
	return s.db.Compact(ctx, []byte{0}, []byte{0xff}, false)
}
