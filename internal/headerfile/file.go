package headerfile

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/isotopp/gonn/internal/disksync"
	"github.com/isotopp/gonn/internal/sitefile"
)

// segmentBlocks is the number of blocks of each segment but the newest: 64 MiB,
// which are about 500,000 rows.
const segmentBlocks = 256

// formatName ends the names of the segments. A gonn that does not know the
// format of a file sees that from its name, and does not take it for damaged.
const formatName = "v1"

var (
	// ErrFormat means that a segment is from another version of gonn.
	ErrFormat = errors.New("unknown format of the header file")
	// ErrOrder means that a row does not have a higher history ID than the one
	// before it.
	ErrOrder = errors.New("row out of order in the header file")
	// ErrClosed means that the file has been closed.
	ErrClosed = errors.New("the header file is closed")
)

// Options are for tests. Zero fields select the defaults. A directory must
// always be opened with the same sizes.
type Options struct {
	BlockSize, SegmentBlocks int
	// WriteAt replaces os.File.WriteAt.
	WriteAt func(file *os.File, data []byte, at int64) (int, error)
}

// File is a header file. Its methods may be called at the same time.
//
// Only full blocks are written, and each is written once. The rows of the last
// block, about 2,000, are in memory and searched there. Close and a crash lose
// them, and the caller appends them again: see Stats.Durable.
type File struct {
	options Options
	buffers sync.Pool // of *[]byte, each for one block

	// appending is held by what changes the file, also while it writes and
	// syncs. mu is not held then, so searches do not wait for the disk.
	appending sync.Mutex
	newNames  bool // the directory is to be synced

	mu  sync.Mutex
	dir string // changes only with appending held too
	// segments are in order of their numbers, the oldest first. Each but the
	// newest counts as whole; what it lacks is damaged.
	segments []*segment
	// rows has the rows that are in no segment yet.
	rows                      *blockWriter
	last, written, durable    int64  // history IDs, or 0
	firstArrived, lastArrived uint32 // of the rows in memory, and of all
	closed                    bool
}

// segment is a file of blocks. The fields behind file are guarded by File.mu.
type segment struct {
	number int64
	file   *os.File
	blocks int
	rows   int
	// first is the lowest history ID, and firstArrived the arrival of its row.
	// They are 0 if no block can be read.
	first        int64
	firstArrived uint32
	damaged      map[int]bool
	// users is the number of searches that read the segment, and one more until
	// it is deleted or the file is closed. The last one closes it.
	users int
}

func segmentName(number int64) string { return fmt.Sprintf("%010d.headers.%s", number, formatName) }

// Open opens the header file in a directory, or makes an empty one. What a crash
// left torn at the end is cut off. If a block in the newest segment is damaged,
// the segment is cut there, and the caller appends the rows again. Damage
// elsewhere stays, and is in Stats.
func Open(dir string, options Options) (_ *File, err error) {
	if options.BlockSize == 0 {
		options.BlockSize = blockSize
	}
	if options.SegmentBlocks == 0 {
		options.SegmentBlocks = segmentBlocks
	}
	if options.WriteAt == nil {
		options.WriteAt = (*os.File).WriteAt
	}
	f := &File{dir: dir, options: options, rows: newBlockWriter(options.BlockSize)}
	f.buffers.New = func() any { return new(make([]byte, options.BlockSize)) }
	defer func() {
		if err != nil {
			for _, s := range f.segments {
				_ = s.file.Close()
			}
			err = fmt.Errorf("open header file: %w", err)
		}
	}()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	numbers, err := findSegments(dir)
	if err != nil {
		return nil, err
	}
	for i, number := range numbers {
		file, err := os.OpenFile(filepath.Join(dir, segmentName(number)), os.O_RDWR, 0)
		if err != nil {
			return nil, err
		}
		s := &segment{number: number, file: file, blocks: options.SegmentBlocks, damaged: map[int]bool{}, users: 1}
		f.segments = append(f.segments, s)
		if i == len(numbers)-1 {
			if err := f.cut(s); err != nil {
				return nil, err
			}
		}
		f.load(s)
	}
	if missing := f.missing(); missing > 0 {
		slog.Warn("segments of the header file are missing; searches find nothing in them", "dir", dir, "segments", missing)
	}
	f.last, f.newNames = f.written, true
	// The process before may have ended before it synced.
	if err := errors.Join(sitefile.SyncDirectory(filepath.Dir(dir)), f.flush()); err != nil {
		return nil, err
	}
	return f, nil
}

// findSegments returns the numbers of the segments, in order.
func findSegments(dir string) ([]int64, error) {
	files, err := os.ReadDir(dir) // Sorted by name.
	if err != nil {
		return nil, err
	}
	var numbers []int64
	for _, file := range files {
		digits, _, found := strings.Cut(file.Name(), ".headers.")
		if !found {
			continue
		}
		number, err := strconv.ParseInt(digits, 10, 64)
		if err != nil || file.Name() != segmentName(number) {
			return nil, &fs.PathError{Op: "read", Path: filepath.Join(dir, file.Name()), Err: ErrFormat}
		}
		numbers = append(numbers, number)
	}
	return numbers, nil
}

// cut cuts the newest segment at its end or at the first block that is not
// good. Blocks that were not synced can reach the disk in any order.
func (f *File) cut(s *segment) error {
	info, err := s.file.Stat()
	if err != nil {
		return err
	}
	raw := f.buffers.Get().(*[]byte)
	defer f.buffers.Put(raw)
	size := int64(f.options.BlockSize)
	whole := int(min(info.Size()/size, int64(f.options.SegmentBlocks)))
	s.blocks = 0
	for s.blocks < whole {
		if _, err := f.read(s, s.blocks, *raw); err != nil {
			slog.Warn("the newest segment of the header file is damaged, its rows are made again from there",
				"file", s.file.Name(), "block", s.blocks, "blocks", whole, "error", err)
			break
		}
		s.blocks++
	}
	if end := int64(s.blocks) * size; end != info.Size() {
		return s.file.Truncate(end)
	}
	return nil
}

// load finds out what the blocks at both ends of a segment say about it.
func (f *File) load(s *segment) {
	raw := f.buffers.Get().(*[]byte)
	defer f.buffers.Put(raw)
	for n := range s.blocks {
		if b, err := f.read(s, n, *raw); err == nil {
			s.first, s.firstArrived = b.id(0), b.arrived(0)
			break
		} else {
			f.damage(s, n, err)
		}
	}
	for n := s.blocks - 1; n >= 0 && s.first != 0; n-- {
		if b, err := f.read(s, n, *raw); err == nil {
			s.rows = b.before + b.rows
			f.written, f.lastArrived = b.id(b.rows-1), b.arrived(b.rows-1)
			break
		} else {
			f.damage(s, n, err)
		}
	}
}

// read reads and checks a block of a segment. It has at least one row.
func (f *File) read(s *segment, n int, raw []byte) (block, error) {
	if _, err := s.file.ReadAt(raw, int64(n)*int64(f.options.BlockSize)); err != nil {
		return block{}, err
	}
	b, err := openBlock(raw)
	if err == nil && b.rows == 0 {
		err = errDamaged
	}
	return b, err
}

// damage takes note of a block that cannot be read, once.
func (f *File) damage(s *segment, n int, err error) {
	f.mu.Lock()
	first, known, dir := len(s.damaged) == 0, s.damaged[n], f.dir
	s.damaged[n] = true
	f.mu.Unlock()
	if first && !known {
		slog.Warn("a segment of the header file is damaged; searches skip the damaged blocks",
			"file", filepath.Join(dir, segmentName(s.number)), "block", n, "error", err)
	}
}

// Append adds a row. Its history ID must be higher than that of the row before
// it, or else Append returns ErrOrder and adds nothing. After any other error the
// row is not added either, and can be appended again; the rows before it are
// still there. Append writes only when a block is full, and syncs only when a
// segment is.
func (f *File) Append(row Row) error {
	f.appending.Lock()
	defer f.appending.Unlock()
	added, err := f.add(row)
	if added || err != nil {
		return err
	}
	if err := f.write(); err != nil {
		return fmt.Errorf("append to header file: %w", err)
	}
	_, err = f.add(row)
	return err
}

// add adds a row to those in memory, unless their block is full.
func (f *File) add(row Row) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return false, ErrClosed
	}
	if row.ID <= f.last {
		return false, fmt.Errorf("%w: history ID %d after %d", ErrOrder, row.ID, f.last)
	}
	if !f.rows.add(row) {
		return false, nil
	}
	f.last, f.lastArrived = row.ID, seconds(row.Arrived)
	if f.rows.rows() == 1 {
		f.firstArrived = f.lastArrived
	}
	return true, nil
}

// write writes the rows in memory as a block. Only the appender changes them, so
// it reads them without mu.
func (f *File) write() error {
	s, err := f.current()
	if err != nil {
		return err
	}
	raw := f.buffers.Get().(*[]byte)
	defer f.buffers.Put(raw)
	f.rows.encode(*raw, s.rows)
	if _, err := f.options.WriteAt(s.file, *raw, int64(s.blocks)*int64(f.options.BlockSize)); err != nil {
		return err // What was written is behind the end. The next try writes over it.
	}
	b, err := openBlock(*raw)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if s.blocks == 0 {
		s.first, s.firstArrived = b.id(0), f.firstArrived
	}
	s.blocks++
	s.rows += b.rows
	f.written = f.last
	f.rows.reset()
	return nil
}

// current returns the segment that has room for a block, a new one if need be.
func (f *File) current() (*segment, error) {
	number := int64(1)
	if len(f.segments) > 0 {
		newest := f.segments[len(f.segments)-1]
		if newest.blocks < f.options.SegmentBlocks {
			return newest, nil
		}
		if err := f.flush(); err != nil {
			return nil, err
		}
		number = newest.number + 1
	}
	file, err := os.OpenFile(filepath.Join(f.dir, segmentName(number)), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	s := &segment{number: number, file: file, damaged: map[int]bool{}, users: 1}
	f.newNames = true
	f.mu.Lock()
	f.segments = append(f.segments, s)
	f.mu.Unlock()
	return s, nil
}

// Sync makes the full blocks durable. The rows of the last block stay in memory:
// a block is written once, and a site with little traffic would have to write
// one for a few rows each time.
func (f *File) Sync() error {
	f.appending.Lock()
	defer f.appending.Unlock()
	if f.isClosed() {
		return ErrClosed
	}
	if err := f.flush(); err != nil {
		return fmt.Errorf("sync header file: %w", err)
	}
	return nil
}

// flush syncs the newest segment. Those before it were synced when they were
// full.
func (f *File) flush() error {
	if f.newNames {
		if err := sitefile.SyncDirectory(f.dir); err != nil {
			return err
		}
	} else if f.durable == f.written {
		return nil
	}
	if len(f.segments) > 0 {
		if err := disksync.Data(f.segments[len(f.segments)-1].file); err != nil {
			return err
		}
	}
	f.newNames = false
	f.mu.Lock()
	f.durable = f.written
	f.mu.Unlock()
	return nil
}

func (f *File) isClosed() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

// DeleteBefore deletes the segments that have only rows with a lower history ID
// than this one, which is that of the oldest article there is. Searches that
// run go on reading them. The newest segment always stays, since it says where
// to go on.
func (f *File) DeleteBefore(id int64) error {
	f.appending.Lock()
	defer f.appending.Unlock()
	if f.isClosed() {
		return ErrClosed
	}
	for f.oldestIsBefore(id) {
		oldest := f.segments[0]
		// The directory is not synced: a segment that comes back after a crash
		// is deleted again.
		if err := os.Remove(filepath.Join(f.dir, segmentName(oldest.number))); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("delete segment of header file: %w", err)
		}
		f.mu.Lock()
		f.segments = append([]*segment(nil), f.segments[1:]...)
		f.mu.Unlock()
		f.release([]*segment{oldest})
	}
	return nil
}

// oldestIsBefore reports whether a later segment begins at the ID or before it.
// The end of the oldest segment itself may be damaged.
func (f *File) oldestIsBefore(id int64) bool {
	for i, s := range f.segments {
		if i > 0 && s.first != 0 {
			return s.first <= id
		}
	}
	return false
}

// release ends the use of segments.
func (f *File) release(segments []*segment) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range segments {
		if s.users--; s.users == 0 {
			_ = s.file.Close() // Nothing written is left to fail.
		}
	}
}

// Move renames the directory of the file, which stays open. There must be nothing
// with the new name. The directory above is not synced.
func (f *File) Move(dir string) error {
	f.appending.Lock()
	defer f.appending.Unlock()
	if f.isClosed() {
		return ErrClosed
	}
	if err := os.Rename(f.dir, dir); err != nil {
		return fmt.Errorf("move header file: %w", err)
	}
	f.mu.Lock()
	f.dir = dir
	f.mu.Unlock()
	return nil
}

// Close syncs the file and closes it. Searches that run come to their end. The
// rows after Stats.Durable are to be appended again after the next Open.
func (f *File) Close() error {
	f.appending.Lock()
	defer f.appending.Unlock()
	if f.isClosed() {
		return nil
	}
	err := f.flush()
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	f.release(f.segments)
	if err != nil {
		return fmt.Errorf("close header file: %w", err)
	}
	return nil
}

// Stats says what a header file holds.
type Stats struct {
	// Rows counts all rows, also those in memory and in most damaged blocks.
	Rows int
	// Bytes is the size of the segments.
	Bytes    int64
	Segments int
	// Oldest and Newest are the arrivals of the first and the last row, or zero.
	Oldest, Newest time.Time
	// Last is the history ID of the last row, and Durable that of the last one
	// that a crash or Close leaves. Both are 0 if there is none. After Open they
	// are the same, and the caller goes on with the article after it.
	Last, Durable int64
	// DamagedBlocks are those that Open or a search could not read. Open reads
	// the ends of each segment, and all of the newest one. MissingSegments is the
	// number of files that are gone between others. Searches find nothing in
	// either. A new file in an empty directory repairs both.
	DamagedBlocks, MissingSegments int
}

// Stats returns the numbers of now. It does not wait for the disk.
func (f *File) Stats() Stats {
	f.mu.Lock()
	defer f.mu.Unlock()
	stats := Stats{Rows: f.rows.rows(), Segments: len(f.segments), Last: f.last, Durable: f.durable, MissingSegments: f.missing()}
	oldest := f.firstArrived
	for i := len(f.segments) - 1; i >= 0; i-- {
		s := f.segments[i]
		stats.Rows += s.rows
		stats.Bytes += int64(s.blocks) * int64(f.options.BlockSize)
		stats.DamagedBlocks += len(s.damaged)
		if s.first != 0 {
			oldest = s.firstArrived
		}
	}
	if stats.Rows > 0 {
		stats.Oldest, stats.Newest = time.Unix(int64(oldest), 0), time.Unix(int64(f.lastArrived), 0)
	}
	return stats
}

// missing returns the number of segments that are gone between others.
func (f *File) missing() int {
	if len(f.segments) == 0 {
		return 0
	}
	return int(f.segments[len(f.segments)-1].number-f.segments[0].number) + 1 - len(f.segments)
}
