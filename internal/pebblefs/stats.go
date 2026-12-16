package pebblefs

import (
	"errors"
	"io/fs"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cockroachdb/pebble/v2"
	"github.com/cockroachdb/pebble/v2/vfs"
)

// Written is how many bytes Pebble has written since New. A write counts once
// it is complete.
type Written struct {
	// Log is what commits wrote to the log.
	Log int64
	// Flushes is what went from memory to tables on level 0, also when Open
	// recovered the log.
	Flushes int64
	// Compactions is what rewrote tables into others, also when the result
	// was thrown away.
	Compactions int64
}

// writeCounts count by the category that Pebble gives each file that it
// creates. The manifest and the other small files are not counted.
type writeCounts struct{ log, flushes, compactions atomic.Int64 }

// of returns the count for a category, or nil. Pebble does not export the
// names of the categories. TestStatisticsAgreeWithPebble notices a change.
func (c *writeCounts) of(category vfs.DiskWriteCategory) *atomic.Int64 {
	switch category {
	case "pebble-wal":
		return &c.log
	case "pebble-memtable-flush":
		return &c.flushes
	case "pebble-compaction":
		return &c.compactions
	}
	return nil
}

// Written never blocks: the counts are the Disk's own, because DB.Metrics
// waits for writes that are held.
func (d *Disk) Written() Written {
	return Written{Log: d.counts.log.Load(), Flushes: d.counts.flushes.Load(), Compactions: d.counts.compactions.Load()}
}

// Size returns the length of all files in the directory of the database,
// those included that Pebble has yet to delete. It asks the filesystem and
// not Pebble, so it does not wait for a write that is held.
func (d *Disk) Size() (int64, error) {
	names, err := d.base.List(d.path)
	if err != nil {
		return 0, err
	}
	var size int64
	for _, name := range names {
		info, err := d.base.Stat(d.base.PathJoin(d.path, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue // deleted since
		}
		if err != nil {
			return 0, err
		}
		size += info.Size()
	}
	return size, nil
}

// ErrBusy says that Pebble did not answer, because it was writing its list of
// tables.
var ErrBusy = errors.New("the article store is busy writing its list of tables")

// debtLimit is how long CompactionDebt waits for Pebble. It is longer than a
// disk normally takes to sync the manifest, and short enough for someone who
// waits for the statistics.
const debtLimit = 500 * time.Millisecond

// debtQuestion is a call of DB.Metrics. Everyone who asks while it runs
// shares it, so no more than one waits in Pebble.
type debtQuestion struct {
	began time.Time
	done  chan struct{}
	debt  uint64 // set before done is closed
}

type debtQuestions struct {
	mu      sync.Mutex
	current *debtQuestion // nil if none is running
}

// CompactionDebt returns Pebble's estimate of the bytes that compactions have
// to rewrite until the tables are in order. Pebble has no count of the
// compactions that wait.
//
// DB.Metrics waits while the manifest is written, and for good if that write
// is held for good. So CompactionDebt returns ErrBusy when the answer has
// taken debtLimit, and then at once until Pebble answers. After Close it
// returns pebble.ErrClosed.
func (d *Disk) CompactionDebt(db *pebble.DB) (uint64, error) {
	question, err := d.askDebt(db)
	if err != nil {
		return 0, err
	}
	limit := time.NewTimer(time.Until(question.began.Add(debtLimit)))
	defer limit.Stop()
	select {
	case <-question.done:
		return question.debt, nil
	case <-limit.C:
		return 0, ErrBusy
	}
}

func (d *Disk) askDebt(db *pebble.DB) (*debtQuestion, error) {
	d.debt.mu.Lock()
	defer d.debt.mu.Unlock()
	if d.debt.current != nil {
		return d.debt.current, nil
	}
	// Like a round, the question counts as running, so that Close does not
	// take the database away from it.
	d.closeMu.Lock()
	defer d.closeMu.Unlock()
	if d.closing {
		return nil, pebble.ErrClosed
	}
	d.running.Add(1)
	question := &debtQuestion{began: time.Now(), done: make(chan struct{})}
	d.debt.current = question
	go func() {
		defer d.running.Done()
		question.debt = db.Metrics().Compact.EstimatedDebt
		d.debt.mu.Lock()
		d.debt.current = nil
		d.debt.mu.Unlock()
		close(question.done)
	}()
	return question, nil
}
