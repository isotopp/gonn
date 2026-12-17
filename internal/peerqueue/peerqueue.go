// Package peerqueue keeps the articles that wait for one peer in a directory
// of segments: text files that only grow, with one line per article.
//
// A process crash loses nothing that was appended, because an append is a
// write to the file. Sync makes appends survive a power loss.
package peerqueue

import (
	"bytes"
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

	"gonn/internal/disksync"
	"gonn/internal/spool"
)

// The current segment is closed, and a new one started, at this size or age.
const (
	segmentSize = 4 << 20
	segmentAge  = time.Hour
)

// Options are for tests. Zero fields select the defaults.
type Options struct {
	SegmentSize int64
	SegmentAge  time.Duration
	// Write replaces os.File.Write for an append.
	Write func(*os.File, []byte) (int, error)
	// FileSync replaces the sync of a file or a directory.
	FileSync func(*os.File) error
}

// Entry is one article that waits for the peer.
type Entry struct {
	QueuedAt  time.Time
	Token     spool.Token
	MessageID string

	// Where its line is. Append does not need it.
	segment *segment
	offset  int64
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
	// file is the last segment, open for appends. It is nil if the next
	// append starts a new one.
	file   *os.File
	closed bool
	// unsynced has the paths of the files and directories to sync.
	unsynced map[string]bool
	// syncFailed is the first failure of a sync.
	syncFailed error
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
	if options.Write == nil {
		options.Write = (*os.File).Write
	}
	if options.FileSync == nil {
		options.FileSync = disksync.File
	}
	segments, err := findSegments(dir)
	if err != nil {
		return nil, fmt.Errorf("open peer queue: %w", err)
	}
	q := &Queue{dir: dir, options: options, segments: segments, unsynced: map[string]bool{}}
	if len(segments) == 0 {
		return q, nil
	}
	// An earlier process may have ended before it synced them.
	q.filesAdded()
	for _, s := range segments {
		q.unsynced[s.path] = true
	}
	if err := q.reopen(segments[len(segments)-1]); err != nil {
		return nil, fmt.Errorf("open peer queue: %w", err)
	}
	return q, nil
}

// reopen opens the last segment for appends, without an incomplete last line.
func (q *Queue) reopen(s *segment) error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(s.path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return err
	}
	s.size = int64(bytes.LastIndexByte(data, '\n') + 1)
	if err := file.Truncate(s.size); err != nil {
		_ = file.Close()
		return err
	}
	q.file = file
	return nil
}

// Read returns the entries of the queue in dir in the order in which Take
// would. It changes nothing, and works while gonn uses the queue.
func Read(dir string) ([]Entry, error) {
	segments, err := findSegments(dir)
	if err != nil {
		return nil, fmt.Errorf("read peer queue: %w", err)
	}
	var entries []Entry
	for _, s := range slices.Backward(segments) {
		more, err := s.take(math.MaxInt)
		if err != nil {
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
	if q.file == nil || q.current().size >= q.options.SegmentSize ||
		entry.QueuedAt.Sub(q.current().started()) >= q.options.SegmentAge {
		if err := q.startSegment(entry.QueuedAt); err != nil {
			return fmt.Errorf("start segment of peer queue: %w", err)
		}
	}
	s := q.current()
	if _, err := q.options.Write(q.file, line); err != nil {
		// Cut off what was written. If that fails, nothing may follow it in
		// this segment; a last line without its end is never read.
		if q.file.Truncate(s.size) != nil {
			_ = q.file.Close()
			q.file = nil
		}
		return fmt.Errorf("append to peer queue: %w", err)
	}
	s.size += int64(len(line))
	q.unsynced[s.path] = true
	return nil
}

func (q *Queue) current() *segment { return q.segments[len(q.segments)-1] }

func (q *Queue) startSegment(at time.Time) error {
	if err := os.Mkdir(q.dir, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	number := at.UnixNano()
	if len(q.segments) > 0 { // The clock may have gone back.
		number = max(number, q.current().number+1)
	}
	s := &segment{number: number, path: segmentPath(q.dir, number)}
	file, err := os.OpenFile(s.path, os.O_WRONLY|os.O_APPEND|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if q.file != nil {
		_ = q.file.Close()
	}
	q.file = file
	q.segments = append(q.segments, s)
	q.filesAdded()
	return nil
}

// filesAdded has the next Sync sync the names of the files, and of dir itself.
func (q *Queue) filesAdded() {
	q.unsynced[q.dir] = true
	q.unsynced[filepath.Dir(q.dir)] = true
}

// Take returns up to limit entries to offer to the peer: those of the newest
// segment first, and within a segment in the order they were appended. It
// leaves out those queued at cutoff or before. Nobody else gets an entry that
// was taken, unless Release gives it back.
//
// A segment that cannot be read does not hold up the others: Take returns the
// error only if it has no entries. The time now has no use until entries can
// be deferred.
func (q *Queue) Take(_, cutoff time.Time, limit int) ([]Entry, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	var entries []Entry
	var failed error
	for _, s := range slices.Backward(q.segments) {
		for len(entries) < limit && s.waiting() {
			taken, err := s.take(limit - len(entries))
			for _, entry := range taken {
				if entry.QueuedAt.After(cutoff) {
					entries = append(entries, entry)
				}
			}
			if err != nil {
				failed = errors.Join(failed, err)
				break
			}
		}
	}
	if len(entries) == 0 && failed != nil {
		return nil, fmt.Errorf("read peer queue: %w", failed)
	}
	return entries, nil
}

// Release gives back entries that were taken but not offered. They are the
// next in line of their segment.
func (q *Queue) Release(entries []Entry) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, entry := range entries {
		entry.segment.released = append(entry.segment.released, entry)
	}
}

// Changed reports whether Sync has something to do or to report.
func (q *Queue) Changed() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.unsynced) > 0 || q.syncFailed != nil
}

// Sync makes every entry appended before the call survive a power loss.
// Appends do not wait for it. After a failure it returns that failure again,
// because the kernel may have dropped what it could not write.
func (q *Queue) Sync() error {
	q.syncing.Lock()
	defer q.syncing.Unlock()
	q.mu.Lock()
	unsynced, failed := q.unsynced, q.syncFailed
	q.unsynced = map[string]bool{}
	q.mu.Unlock()
	if failed != nil {
		return failed
	}
	for _, path := range slices.Sorted(maps.Keys(unsynced)) {
		if err := q.syncPath(path); err != nil {
			err = fmt.Errorf("sync peer queue: %w", err)
			q.mu.Lock()
			q.syncFailed = err
			q.mu.Unlock()
			return err
		}
	}
	return nil
}

func (q *Queue) syncPath(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	return q.options.FileSync(file)
}

// Close ends appends. It does not sync.
func (q *Queue) Close() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed = true
	if q.file == nil {
		return nil
	}
	err := q.file.Close()
	q.file = nil
	return err
}
