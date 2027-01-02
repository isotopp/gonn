// Package peerqueue keeps the articles that wait for one peer in a directory
// of segments: text files that only grow, with one line per article. A segment
// is deleted once every entry in it is settled: the peer has answered, or the
// entry is too old or purged.
//
// A process crash loses nothing that was appended, because an append is a
// write to the file. Sync makes appends survive a power loss. It also saves
// which entries are settled, so what was settled after the last Sync may be
// offered again after a crash.
package peerqueue

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/disksync"
	"github.com/isotopp/gonn/internal/latency"
	"github.com/isotopp/gonn/internal/spool"
)

const (
	// The current segment is closed, and a new one started, at this size or age.
	segmentSize = 4 << 20
	segmentAge  = time.Hour
	// With maxDeferred deferred entries, Take returns no others.
	maxDeferred = 10_000
)

// Options are for tests and the fault hooks of a gonnfaults build. Zero fields
// select the defaults.
type Options struct {
	SegmentSize int64
	SegmentAge  time.Duration
	MaxDeferred int
	// Write replaces os.File.Write.
	Write func(*os.File, []byte) (int, error)
	// FileSync replaces the sync of a file or a directory.
	FileSync func(*os.File) error
	// Dropped, if set, is told how many entries Take and Expire settled since they were
	// too old, and how many since their article is gone. It must not call the queue.
	Dropped func(expired, gone int)
}

// Entry is one article that waits for the peer.
type Entry struct {
	QueuedAt  time.Time
	Token     spool.Token
	MessageID string

	// Sequence names the entry in its queue. It is never 0, and does not change
	// when the queue is opened again. Append does not need it.
	Sequence int64

	// Alone has Take return the entry without any other once it is deferred. The
	// caller sets it before Defer.
	Alone bool

	segment *segment
}

// Queue is the queue of one peer. Its methods may be called at the same time.
type Queue struct {
	dir     string
	options Options

	// syncing is held for a whole Sync, mu never while a file is synced.
	syncing sync.Mutex
	mu      sync.Mutex
	// segments are in the order they were started.
	segments []*segment
	// file is the last segment, open for appends. It is nil if that is closed,
	// and the next append starts a new one.
	file   *os.File
	closed bool
	// unsynced has the paths of the files and directories to sync.
	unsynced map[string]bool
	// syncFailed is the first failure of a sync.
	syncFailed error
	syncs      latency.Histogram
}

// Open opens the queue in dir, and cuts off an incomplete line that a crash
// left at its end. It makes nothing: the first Append does, also dir. The
// directory above must exist by then.
func Open(dir string, options Options) (*Queue, error) {
	if options.SegmentSize == 0 {
		options.SegmentSize = segmentSize
	}
	if options.SegmentAge == 0 {
		options.SegmentAge = segmentAge
	}
	if options.MaxDeferred == 0 {
		options.MaxDeferred = maxDeferred
	}
	if options.Write == nil {
		options.Write = (*os.File).Write
	}
	if options.FileSync == nil {
		options.FileSync = disksync.File
	}
	q := &Queue{dir: dir, options: options, unsynced: map[string]bool{}}
	if err := q.load(); err != nil {
		return nil, fmt.Errorf("open peer queue: %w", err)
	}
	return q, nil
}

func (q *Queue) load() error {
	numbers, err := findSegments(q.dir)
	if err != nil {
		return err
	}
	for _, number := range numbers {
		s, progress, err := loadSegment(q.dir, number)
		if err := s.cannotRead(err); err != nil {
			return err
		}
		if s.broken { // As far as its name tells. See Append.
			s.newest = time.Unix(0, number).Add(q.options.SegmentAge)
		} else if !progress { // It must not come into use when the segment has grown.
			if err := os.Remove(s.progressPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		q.segments = append(q.segments, s)
		// An earlier process may have ended before it synced the segment.
		q.unsynced[s.path()] = true
	}
	if err := removeOldProgress(q.dir, q.segments); err != nil || len(q.segments) == 0 {
		return err
	}
	q.namesChanged()
	if !q.current().broken {
		file, err := os.OpenFile(q.current().path(), os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			return err
		}
		if err := file.Truncate(q.current().size); err != nil {
			_ = file.Close()
			return err
		}
		q.file = file
	}
	return q.removeSettled()
}

// Read returns the entries of the queue in dir in the order in which Take would
// after a restart. It changes nothing, and works while gonn uses the queue: then
// it may still return what was settled since the last Sync.
func Read(dir string) ([]Entry, error) {
	numbers, err := findSegments(dir)
	if err != nil {
		return nil, fmt.Errorf("read peer queue: %w", err)
	}
	var entries []Entry
	for _, number := range slices.Backward(numbers) {
		s, _, err := loadSegment(dir, number)
		if errors.Is(err, fs.ErrNotExist) {
			continue // All of it has been settled meanwhile.
		}
		var more []Entry
		if err == nil {
			more, err = s.take(time.Time{}, math.MaxInt)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("read peer queue: %w", err)
		}
		entries = append(entries, more...)
	}
	return entries, nil
}

// Append adds an entry. The kernel has it when Append returns, and after an
// error nothing of it is left.
func (q *Queue) Append(entry Entry) error {
	line := entry.line()
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return fmt.Errorf("append to peer queue: %w", fs.ErrClosed)
	}
	if q.file == nil || q.current().broken || q.current().size >= q.options.SegmentSize ||
		entry.QueuedAt.Sub(q.current().first).Abs() >= q.options.SegmentAge { // The clock may have gone back.
		if err := q.startSegment(entry.QueuedAt); err != nil {
			return fmt.Errorf("start segment of peer queue: %w", err)
		}
	}
	s := q.current()
	if _, err := q.options.Write(q.file, line); err != nil {
		// Cut off what was written. If that fails, nothing may follow it in
		// this segment; a last line without its end is never read.
		if q.file.Truncate(s.size) != nil {
			q.closeCurrent()
		}
		return fmt.Errorf("append to peer queue: %w", err)
	}
	s.size += int64(len(line))
	s.unread++
	s.queued(entry.QueuedAt)
	q.unsynced[s.path()] = true
	return nil
}

func (q *Queue) current() *segment { return q.segments[len(q.segments)-1] }

func (q *Queue) startSegment(at time.Time) error {
	if err := os.Mkdir(q.dir, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	number := at.UnixNano()
	if len(q.segments) > 0 { // The clock may have gone back.
		number = max(number, q.current().number+q.current().size+1)
	}
	s := &segment{dir: q.dir, number: number, first: at, held: map[int64]held{}}
	file, err := os.OpenFile(s.path(), os.O_WRONLY|os.O_APPEND|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	q.closeCurrent()
	q.file = file
	q.segments = append(q.segments, s)
	q.namesChanged()
	_ = q.removeSettled() // It is tried again.
	return nil
}

func (q *Queue) closeCurrent() {
	if q.file != nil {
		_ = q.file.Close()
		q.file = nil
	}
}

// removeSettled deletes the segments in which every entry is settled, but not the
// one that is open for appends. One that it cannot delete stays for the next
// call.
func (q *Queue) removeSettled() error {
	if q.closed { // The files may belong to another Queue by now.
		return nil
	}
	var failed error
	last := len(q.segments) - 1
	var kept []*segment
	for i, s := range q.segments {
		if !s.settled() || i == last && q.file != nil {
			kept = append(kept, s)
		} else if err := s.remove(); err != nil {
			failed = errors.Join(failed, err)
			kept = append(kept, s)
		} else {
			q.namesChanged()
		}
	}
	q.segments = kept
	return failed
}

// namesChanged has the next Sync sync the names of the files, and of dir itself.
func (q *Queue) namesChanged() {
	q.unsynced[q.dir] = true
	q.unsynced[filepath.Dir(q.dir)] = true
}

// Take returns up to limit entries to offer to the peer. Nobody else gets them
// until Release or Defer gives them back. Those queued at cutoff or before are
// settled instead.
//
// First come the entries that were not deferred: those of the newest segment
// first, and within a segment in the order they were appended. Then come the
// deferred ones whose time has come by now, the one that has waited longest
// first. So one that fails each time goes behind all others. One with Entry.Alone
// comes only if there is nothing before it, and nothing comes with it.
//
// Once there are Options.MaxDeferred deferred entries, also if they are due or
// somebody has them, Take returns no others, so that their number stays small.
//
// A segment that cannot be read is logged, and stays out of use until a restart.
// Take returns an error only if it has no entries.
func (q *Queue) Take(now, cutoff time.Time, limit int) ([]Entry, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return nil, fmt.Errorf("read peer queue: %w", fs.ErrClosed)
	}
	if q.file != nil && q.current().settled() && now.Sub(q.current().first).Abs() >= q.options.SegmentAge {
		q.closeCurrent() // An idle queue leaves no files.
	}
	defer q.removeSettled()
	defer q.reportDropped()
	deferred := 0
	var due []held
	for _, s := range q.segments {
		for _, h := range s.held {
			if h.due.IsZero() {
				continue
			}
			deferred++
			if !h.taken && !h.due.After(now) {
				due = append(due, h)
			}
		}
	}
	var entries []Entry
	var failed error
	if deferred < q.options.MaxDeferred {
		for _, s := range slices.Backward(q.segments) {
			if len(entries) == limit {
				break
			}
			taken, err := s.take(cutoff, limit-len(entries))
			entries = append(entries, taken...)
			failed = errors.Join(failed, s.cannotRead(err))
		}
	}
	slices.SortFunc(due, func(a, b held) int {
		return cmp.Or(a.due.Compare(b.due), cmp.Compare(a.entry.Sequence, b.entry.Sequence))
	})
	for _, h := range due {
		if len(entries) == limit || h.entry.Alone && len(entries) > 0 {
			break
		}
		entries = h.entry.segment.hand(h.entry, cutoff, entries)
		if h.entry.Alone && len(entries) > 0 {
			break
		}
	}
	if len(entries) == 0 && failed != nil {
		return nil, fmt.Errorf("read peer queue: %w", failed)
	}
	return entries, nil
}

// Settle, Defer and Release end what Take began. Only who has an entry may call
// one of them for it, and only once: afterwards somebody else may have it. For an
// entry that is settled or purged they do nothing.

// Settle forgets entries for good, whatever the reason.
func (q *Queue) Settle(entries []Entry) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, entry := range entries {
		if _, found := entry.segment.held[entry.Sequence]; found {
			delete(entry.segment.held, entry.Sequence)
			entry.segment.changed = true
		}
	}
	_ = q.removeSettled() // It is tried again.
}

// Defer gives back entries that Take shall not return before the time until.
func (q *Queue) Defer(entries []Entry, until time.Time) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, entry := range entries {
		if _, found := entry.segment.held[entry.Sequence]; found {
			entry.segment.held[entry.Sequence] = held{entry: entry, due: until}
		}
	}
}

// Release gives back entries that were not offered. They go where Take found
// them.
func (q *Queue) Release(entries []Entry) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, entry := range entries {
		if h, found := entry.segment.held[entry.Sequence]; found {
			h.taken = false
			entry.segment.held[entry.Sequence] = h
		}
	}
}

// Waiting returns how many entries are not settled, also those that somebody has.
// It leaves out the segments in which every entry was queued at cutoff or before.
func (q *Queue) Waiting(cutoff time.Time) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	waiting := 0
	for _, s := range q.segments {
		if s.newest.After(cutoff) {
			waiting += s.waiting()
		}
	}
	return waiting
}

// Purge settles every entry but those in transfer, of which the caller gives the
// sequences, and returns how many it settled. They do not come back after a
// crash, unless the disk is so full that Purge, which deletes files first, cannot
// save the progress of a segment with an entry in transfer.
func (q *Queue) Purge(inTransfer []int64) (int, error) {
	return q.settleSegments("purge", inTransfer, func(*segment) (bool, error) { return true, nil })
}

// Expire deletes the segments in which every entry was queued at cutoff or before,
// or its article is gone, and returns how many entries that settles. It leaves a
// segment alone while somebody has an entry of it. Of one that cannot be read,
// only the age counts.
func (q *Queue) Expire(cutoff time.Time, gone func(spool.Token) bool) (int, error) {
	return q.settleSegments("expire", nil, func(s *segment) (bool, error) { return s.expired(cutoff, gone) })
}

// settleSegments settles all but the given entries of the segments that choose
// selects, deletes the files that it can, and saves the rest.
func (q *Queue) settleSegments(what string, except []int64, choose func(*segment) (bool, error)) (int, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return 0, fmt.Errorf("%s peer queue: %w", what, fs.ErrClosed)
	}
	settled := 0
	var failed error
	for _, s := range q.segments {
		chosen, err := choose(s)
		failed = errors.Join(failed, err)
		if chosen {
			settled += s.settleAll(except)
		}
	}
	q.reportDropped()
	if q.file != nil && q.current().settled() {
		q.closeCurrent()
	}
	if failed = errors.Join(failed, q.removeSettled(), q.saveProgress()); failed != nil {
		return settled, fmt.Errorf("%s peer queue: %w", what, failed)
	}
	return settled, nil
}

// reportDropped tells Options.Dropped what the segments have counted.
func (q *Queue) reportDropped() {
	expired, gone := 0, 0
	for _, s := range q.segments {
		expired, gone = expired+s.expiredEntries, gone+s.goneEntries
		s.expiredEntries, s.goneEntries = 0, 0
	}
	if q.options.Dropped != nil && expired+gone > 0 {
		q.options.Dropped(expired, gone)
	}
}

// saveProgress writes the progress files that have changed. A lack of space is no
// failure: the next call tries again, and until then a crash only causes repeated
// offers.
func (q *Queue) saveProgress() error {
	for _, s := range q.segments {
		if !s.changed {
			continue
		}
		err := s.writeProgress(q.options.Write)
		if err == nil {
			s.changed = false
		} else if admissionstate.Classify(err) != admissionstate.Temporary {
			return err
		}
	}
	return nil
}

// Changed reports whether Sync has something to do or to report.
func (q *Queue) Changed() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.unsynced) > 0 || q.syncFailed != nil ||
		slices.ContainsFunc(q.segments, func(s *segment) bool { return s.changed })
}

// Sync makes every entry appended before the call survive a power loss.
// Appends do not wait for that. It also saves which entries are settled, so that
// a process crash does not bring them back. After a failure it returns that
// failure again, because the kernel may have dropped what it could not write. A
// queue that is closed, also meanwhile, has nothing to sync and does not fail.
func (q *Queue) Sync() error {
	q.syncing.Lock()
	defer q.syncing.Unlock()
	began := time.Now()
	unsynced, err := q.beginSync()
	for _, path := range slices.Sorted(maps.Keys(unsynced)) {
		if err == nil {
			err = q.syncPath(path)
		}
	}
	if len(unsynced) > 0 {
		q.syncs.Observe(time.Since(began))
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return nil
	}
	if err != nil && q.syncFailed == nil {
		q.syncFailed = fmt.Errorf("sync peer queue: %w", err)
	}
	return q.syncFailed
}

// SyncDurations returns how long each Sync took that had files to sync.
func (q *Queue) SyncDurations() latency.Snapshot { return q.syncs.Snapshot() }

// beginSync saves the progress, and returns the paths to sync.
func (q *Queue) beginSync() (map[string]bool, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.syncFailed != nil || q.closed {
		return nil, nil
	}
	unsynced := q.unsynced
	q.unsynced = map[string]bool{}
	return unsynced, q.saveProgress()
}

func (q *Queue) syncPath(path string) error {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // All of the segment has been settled.
	}
	if admissionstate.LacksFiles(err) { // Nothing is lost. The next Sync tries again.
		q.mu.Lock()
		defer q.mu.Unlock()
		q.unsynced[path] = true
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()
	return q.options.FileSync(file)
}

// Close saves which entries are settled, and closes the queue. It does not sync.
// What others do with their entries afterwards has no effect.
func (q *Queue) Close() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return nil
	}
	q.closed = true
	q.closeCurrent()
	if err := q.saveProgress(); err != nil {
		return fmt.Errorf("close peer queue: %w", err)
	}
	return nil
}
