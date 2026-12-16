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
