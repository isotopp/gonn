package pebblefs

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cockroachdb/pebble/v2"
	"github.com/cockroachdb/pebble/v2/vfs"
)

// compactionCategory is how Pebble marks the tables that a compaction writes,
// but not those of a flush.
const compactionCategory vfs.DiskWriteCategory = "pebble-compaction"

// flushCategory is how Pebble marks the tables of a flush.
const flushCategory vfs.DiskWriteCategory = "pebble-memtable-flush"

const (
	// A compaction that ran out of space is tried again after firstPause. The
	// pause doubles with each failure, up to lastPause, because each attempt
	// can write as much as is free. It ends early when there is more space
	// than the last attempt had. Without a file descriptor the pause stays
	// short, since nothing tells when there is one.
	firstPause = time.Second
	lastPause  = time.Minute
	// A flush whose table cannot be synced for lack of space is tried again
	// after flushPause.
	flushPause = 500 * time.Millisecond
)

// compactions lets compactions give up when the disk is full. If their writes
// were held like all others, the part that is written would keep the disk
// full. Instead Pebble gets an error, deletes the output and keeps the input.
// No commit depends on it, and Pebble tries again.
//
// Pebble tries again at once, so the next compaction waits here, before it
// creates its first table.
type compactions struct {
	// starved is what the last one lacked, from the first failure until a
	// compaction succeeds.
	starved atomic.Pointer[error]
	// stalled counts the commits that Pebble makes wait, usually because it
	// has too many tables that should be compacted. It is at most 1.
	stalled atomic.Int64

	mu    sync.Mutex
	pause time.Duration // the last one, 0 if the last compaction succeeded
	shut  bool          // the next compaction must wait
	until time.Time     // for this long
	free  uint64        // the most space that the current attempts have found
	want  uint64        // or until this much is free
}

// retryFlush gives up a table of a flush that could not be synced for lack of
// space. Some filesystems find room for data only then. The sync cannot be
// repeated, but the table can: its content is still in memory and in the log,
// and Pebble deletes it and writes a new one at once. So this waits a moment.
// Until a flush succeeds the disk is full.
func (d *Disk) retryFlush(err error) error {
	d.flushStarved.Store(true)
	for began := time.Now(); time.Since(began) < flushPause && !d.isClosing(); {
		time.Sleep(retryEvery)
		d.enter()
	}
	return &givenUp{err}
}

// givenUp is the error that Pebble gets. It counts as a cancelled
// compaction: Pebble then picks another at once. After other errors it leaves
// the tables alone for a while, and if nothing is written then, it never comes
// back to them.
type givenUp struct{ err error }

func (e *givenUp) Error() string        { return fmt.Sprintf("given up: %v", e.err) }
func (e *givenUp) Unwrap() error        { return e.err }
func (e *givenUp) Is(target error) bool { return target == pebble.ErrCancelledCompaction }

// begin reports whether a compaction may create a table now.
func (c *compactions) begin(s space) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.shut && time.Now().Before(c.until) && (s.err != nil || s.free < c.want) {
		return false
	}
	c.shut = false
	if s.err == nil {
		c.free = max(c.free, s.free)
	}
	return true
}

// failed notes that a compaction failed with err because of why.
func (c *compactions) failed(why, err error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.starved.Store(&why)
	c.pause = min(max(2*c.pause, firstPause), lastPause)
	if why != ErrFull {
		c.pause = firstPause
	}
	c.until = time.Now().Add(c.pause)
	c.shut = true
	if c.free > 0 { // Otherwise another attempt failed at the same time.
		c.want = c.free + reserve
		c.free = 0
	}
	return &givenUp{err}
}

func (c *compactions) succeeded() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.starved.Store(nil)
	c.pause, c.shut, c.free = 0, false, 0
}

// waitToCompact returns when a compaction may create a table. While the
// database closes, it returns an error, since Close waits for compactions.
func (d *Disk) waitToCompact() error {
	for {
		d.enter()
		if d.isClosing() {
			return &givenUp{ErrFull}
		}
		if d.compactions.begin(*d.space.Load()) {
			return nil
		}
		time.Sleep(retryEvery)
	}
}

// tryCompaction makes an operation on a table of a compaction. It returns only
// an error after which it can be tried again. The table is then never used:
// Pebble deletes it. So
// this is safe also for a sync.
func (d *Disk) tryCompaction(op, name string, attempt func() error) error {
	d.enter()
	err := attempt()
	if err == nil {
		return nil
	}
	if why := lack(op, err); why != nil {
		return d.compactions.failed(why, err)
	}
	d.fail(op, name, err)
	d.holdForGood()
	return err
}
