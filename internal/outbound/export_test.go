package outbound

import (
	"context"
	"time"

	"gonn/internal/queue"
)

// MaxUnwritten is maxUnwritten.
const MaxUnwritten = maxUnwritten

// WriteSettled remembers n settled entries because of err, and then tries to
// write them to store.
func WriteSettled(ctx context.Context, store *queue.Store, n int, err error) error {
	var u unwritten
	entries := make([]queue.Entry, n)
	for i := range entries {
		entries[i].Sequence = int64(i + 1)
	}
	if err := u.settle("down", entries, err); err != nil {
		return err
	}
	return u.write(ctx, "down", store, time.Now())
}
