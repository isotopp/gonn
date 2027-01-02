// Package spool retains unframed articles in fixed-size cyclic files.
package spool

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/disksync"
	"github.com/isotopp/gonn/internal/latency"
)

const (
	// Put the immutable header and the two cursor copies on separate pages.
	pageSize         = 4096
	dataStart        = 3 * pageSize
	fileHeaderSize   = 36
	cursorHeaderSize = 36
	rangeCursorSize  = 52
	recordHeaderSize = 28

	// Version 1 cursors hold only the end position. Files written by older
	// releases still open, and their next cursor update uses version 2.
	legacyCursorSize = 20

	fileMagic         = "GONNCYC1"
	cursorMagic       = "GONNCUR2"
	legacyCursorMagic = "GONNCUR1"
	recordMagic       = "GONNREC1"

	// Version 3 cursors add the range of records a crash left unchecked.
	// gonn writes them only while that range is not yet overwritten, and
	// version 2 otherwise, so a release that knows only version 2 can still
	// open the buffer unless a crash's records are pending.
	rangeCursorMagic = "GONNCUR3"
)

// Defaults for Options fields left at zero.
const (
	DefaultReserve      = 64 << 20
	DefaultSyncInterval = time.Second
	DefaultSyncBytes    = 64 << 20
)

// ErrUnavailable means the token no longer resolves to a complete article.
var ErrUnavailable = errors.New("buffer article unavailable")

// ErrRecordDoesNotFit identifies an article that cannot fit in one cycbuff.
var ErrRecordDoesNotFit = errors.New("article does not fit in buffer")

// ErrInvalidFile identifies an incomplete or invalid cycbuff file.
var ErrInvalidFile = errors.New("invalid cycbuff file")

// Token locates one article in one incarnation of a cycbuff. Position is a
// monotonically increasing byte offset. It encodes both the wrap and the file
// location so two equal-sized records at the same physical offset never share a
// token.
type Token struct {
	BufferID [16]byte
	Position int64
	Length   int64
}

// Options control how often a Buffer forces its data to stable storage.
//
// A cursor write reserves Reserve bytes of positions ahead of the write
// position and syncs, so ordinary appends do not sync. After a crash the
// buffer resumes at the reserved position. Retained articles that the
// reservation would have overwritten become unavailable, which keeps every
// old token from resolving to newer bytes. The reservation is capped at a
// sixteenth of the buffer.
//
// Appended articles become durable at the next background sync, which runs
// every SyncInterval or once SyncBytes have been written since the last sync,
// whichever comes first. A negative value disables that trigger.
//
// When Kick is set, the buffer starts no background sync: its owner syncs
// it, as the daemon's sync round does, and SyncInterval is unused. Once
// SyncBytes have been written since the last sync, each append calls Kick
// instead of syncing, so the owner can start a sync early. Kick must not
// block. The buffer's own sync of its cursor reservation stays: it makes
// the buffer durable before an append may overwrite older records.
//
// FileSync, when set, replaces the platform's data sync for every sync of
// the file. FileWrite, when set, replaces os.File.WriteAt for the writes of
// article records; the cursor writes keep WriteAt. Both are test seams.
//
// An article write that fails with an error admissionstate.Classify calls
// permanent (EIO, EROFS) marks the buffer failed, as a failed sync does:
// it refuses further appends until it is opened again. The buffer then
// reports itself changed and calls Kick, or its own flusher, so that the
// next sync both syncs the records written before and returns the failure,
// which is how the owner learns of it. Any other write error defers only
// that article. A failed sync of the cursor reservation is reported the
// same way, but the next sync only returns the failure, as after any
// failed sync.
type Options struct {
	Reserve      int64
	SyncInterval time.Duration
	SyncBytes    int64
	Kick         func()
	FileSync     func(*os.File) error
	FileWrite    func(file *os.File, p []byte, offset int64) (int, error)
}

func (o Options) withDefaults() Options {
	if o.Reserve == 0 {
		o.Reserve = DefaultReserve
	}
	if o.SyncInterval == 0 {
		o.SyncInterval = DefaultSyncInterval
	}
	if o.SyncBytes == 0 {
		o.SyncBytes = DefaultSyncBytes
	}
	return o
}

// cursor is one persisted copy of the write state. Reserved is the highest
// position any record can occupy, and the position at which writing resumes
// after a crash. Every record that ends at or before Durable was on stable
// storage when the cursor was written. Generation orders the two copies.
// Records that start before checkTo and end at or after checkFrom were
// written before a crash and may be torn, so their payload is checked
// before they count as available; the range is empty when they are equal.
type cursor struct {
	generation int64
	reserved   int64
	durable    int64
	checkFrom  int64
	checkTo    int64
}

// Buffer is a cyclic file open for one writer and concurrent readers.
type Buffer struct {
	file     *os.File
	id       [16]byte
	capacity int64
	reserve  int64
	// Records that start before checkTo and end at or after checkFrom were
	// written before a crash and may be torn, so availability checks verify
	// their payload. The range covers the last crash and any earlier one
	// whose records are not yet overwritten, and it survives a clean close.
	// Records written since this Open start at or after checkTo.
	checkFrom int64
	checkTo   int64

	// Serialize appends and cursor updates. A reader checks the published
	// end before reading the record and never takes the writer lock.
	writer        sync.Mutex
	slot          int64
	cursor        cursor
	end           atomic.Int64
	unsynced      atomic.Int64
	syncs         atomic.Int64
	syncNanos     atomic.Int64
	syncDurations latency.Histogram

	// Serialize data syncs. A sync never holds the writer lock. Close
	// holds it too, and closed (under syncer) makes a later Sync a no-op.
	syncer    sync.Mutex
	closed    bool
	syncBytes int64
	fileSync  func(*os.File) error
	fileWrite func(*os.File, []byte, int64) (int, error)
	// failure is the first sync or permanent write failure; it refuses
	// appends. syncFailed is set once a sync failed, after which Sync no
	// longer syncs.
	failure    atomic.Pointer[error]
	syncFailed atomic.Bool
	// onFull is called once SyncBytes are unsynced: Options.Kick, or a
	// kick of the buffer's own flusher.
	onFull    func()
	kick      chan struct{}
	stop      chan struct{}
	stopped   chan struct{}
	closeOnce sync.Once
}

// Create preallocates a new cycbuff of the given total file size in bytes.
func Create(path string, size int64) (err error) {
	if size <= dataStart+recordHeaderSize {
		return fmt.Errorf("buffer size %d is too small", size)
	}
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, file.Close())
		if err != nil {
			_ = os.Remove(path)
		}
	}()
	if err := allocate(file, size); err != nil {
		return fmt.Errorf("preallocate buffer file %q: %w", path, err)
	}

	var header [fileHeaderSize]byte
	copy(header[:8], fileMagic)
	if _, err := rand.Read(header[8:24]); err != nil {
		return err
	}
	binary.LittleEndian.PutUint64(header[24:32], uint64(size))
	binary.LittleEndian.PutUint32(header[32:], crc32.ChecksumIEEE(header[:32]))
	if _, err := file.WriteAt(header[:], 0); err != nil {
		return err
	}
	if err := writeCursor(file, 0, cursor{generation: 1}); err != nil {
		return err
	}
	return disksync.File(file)
}

// Open opens a cycbuff with default Options.
func Open(path string) (*Buffer, error) {
	return OpenWithOptions(path, Options{})
}

// OpenWithOptions finds the latest complete cursor without scanning retained
// articles, and starts the background sync unless options.Kick is set.
func OpenWithOptions(path string, options Options) (*Buffer, error) {
	options = options.withDefaults()
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = file.Close()
		}
	}()
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return nil, fmt.Errorf("lock buffer file %q: %w", path, err)
	}

	var header [fileHeaderSize]byte
	if _, err := file.ReadAt(header[:], 0); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%w: truncated header", ErrInvalidFile)
		}
		return nil, err
	}
	if string(header[:8]) != fileMagic || binary.LittleEndian.Uint32(header[32:]) != crc32.ChecksumIEEE(header[:32]) {
		return nil, fmt.Errorf("%w: invalid header", ErrInvalidFile)
	}
	stat, err := file.Stat()
	if err != nil {
		return nil, err
	}
	size := stat.Size()
	if size <= dataStart+recordHeaderSize || binary.LittleEndian.Uint64(header[24:32]) != uint64(size) {
		return nil, fmt.Errorf("%w: size does not match header", ErrInvalidFile)
	}
	slot, current, found := recoverCursor(file)
	if !found {
		return nil, fmt.Errorf("%w: invalid cursors", ErrInvalidFile)
	}
	capacity := size - dataStart
	checkFrom, checkTo := uncheckedRange(current, capacity)
	buffer := &Buffer{
		file: file, id: [16]byte(header[8:24]), capacity: capacity,
		reserve:   max(0, min(options.Reserve, capacity/16)),
		checkFrom: checkFrom,
		checkTo:   checkTo,
		slot:      slot,
		cursor:    current,
		syncBytes: options.SyncBytes,
		fileSync:  options.FileSync,
		fileWrite: options.FileWrite,
		kick:      make(chan struct{}, 1),
		stop:      make(chan struct{}),
		stopped:   make(chan struct{}),
	}
	if buffer.fileSync == nil {
		buffer.fileSync = disksync.Data
	}
	buffer.end.Store(current.reserved)
	if options.Kick != nil {
		buffer.onFull = options.Kick
		close(buffer.stopped)
	} else {
		buffer.onFull = buffer.kickFlusher
		go buffer.flush(options.SyncInterval)
	}
	ok = true
	return buffer, nil
}

// uncheckedRange returns the records to check after opening at current:
// those written after the last sync before a crash, joined with the range
// an earlier crash left that the ring has not yet overwritten. Without a
// crash the range is empty at the reserved position, which still checks
// the record that ends there.
func uncheckedRange(current cursor, capacity int64) (from, to int64) {
	from, to = current.durable, current.reserved
	if current.checkFrom < current.checkTo && current.checkTo > current.reserved-capacity {
		from, to = min(from, current.checkFrom), max(to, current.checkTo)
	}
	return from, to
}

// recoverCursor selects the newest valid cursor copy. Two legacy copies
// select the larger end, and every record after the smaller one is suspect.
func recoverCursor(file *os.File) (int64, cursor, bool) {
	first, firstOK := readCursor(file, 0)
	second, secondOK := readCursor(file, 1)
	switch {
	case !firstOK && !secondOK:
		return 0, cursor{}, false
	case !secondOK:
		return 0, first, true
	case !firstOK:
		return 1, second, true
	}
	durable := min(first.durable, second.durable)
	if second.generation > first.generation ||
		second.generation == first.generation && second.reserved > first.reserved {
		if second.generation == 0 {
			second.durable = durable
		}
		return 1, second, true
	}
	if first.generation == 0 {
		first.durable = durable
	}
	return 0, first, true
}

// ID identifies this incarnation of the cycbuff in storage tokens.
func (b *Buffer) ID() [16]byte { return b.id }

// OverwrittenBefore returns the position below which every record has been
// overwritten. Positions never repeat, so a record below it never becomes
// readable again.
func (b *Buffer) OverwrittenBefore() int64 {
	return max(0, b.end.Load()-b.capacity)
}

// End returns the write position: the position at which the next record
// starts. It only increases. After a reopen it resumes at the reserved
// position, which skips the reservation when the buffer was not closed.
func (b *Buffer) End() int64 {
	return b.end.Load()
}

// Fill returns how many bytes of the data area hold records, and the size of
// the data area. Once the buffer has wrapped, the whole area holds records.
// After a reopen the write position resumes at the reserved position, so
// the reservation counts as filled.
func (b *Buffer) Fill() (used, capacity int64) {
	return min(b.end.Load(), b.capacity), b.capacity
}

// Size is the preallocated file size, including its headers.
func (b *Buffer) Size() int64 {
	return b.capacity + dataStart
}

func readCursor(file *os.File, slot int64) (cursor, bool) {
	var raw [rangeCursorSize]byte
	if _, err := file.ReadAt(raw[:], (1+slot)*pageSize); err != nil {
		return cursor{}, false
	}
	if string(raw[:8]) == legacyCursorMagic {
		end := binary.LittleEndian.Uint64(raw[8:16])
		ok := end <= math.MaxInt64 &&
			binary.LittleEndian.Uint32(raw[16:legacyCursorSize]) == crc32.ChecksumIEEE(raw[:16])
		return cursor{reserved: int64(end), durable: int64(end)}, ok
	}
	if string(raw[:8]) == rangeCursorMagic {
		value, ok := decodeCursor(raw[:])
		from := binary.LittleEndian.Uint64(raw[32:40])
		to := binary.LittleEndian.Uint64(raw[40:48])
		ok = ok && from <= to && to <= uint64(value.reserved) &&
			binary.LittleEndian.Uint32(raw[48:rangeCursorSize]) == crc32.ChecksumIEEE(raw[:48])
		value.checkFrom, value.checkTo = int64(from), int64(to)
		return value, ok
	}
	value, ok := decodeCursor(raw[:])
	return value, ok && string(raw[:8]) == cursorMagic &&
		binary.LittleEndian.Uint32(raw[32:cursorHeaderSize]) == crc32.ChecksumIEEE(raw[:32])
}

// decodeCursor reads the fields versions 2 and 3 share; the caller checks
// the magic and the checksum.
func decodeCursor(raw []byte) (cursor, bool) {
	generation := binary.LittleEndian.Uint64(raw[8:16])
	reserved := binary.LittleEndian.Uint64(raw[16:24])
	durable := binary.LittleEndian.Uint64(raw[24:32])
	ok := generation <= math.MaxInt64 && reserved <= math.MaxInt64 && durable <= reserved
	return cursor{generation: int64(generation), reserved: int64(reserved), durable: int64(durable)}, ok
}

// writeCursor writes version 3 while value has records to check, and
// version 2 otherwise.
func writeCursor(file *os.File, slot int64, value cursor) error {
	var raw [rangeCursorSize]byte
	copy(raw[:8], cursorMagic)
	binary.LittleEndian.PutUint64(raw[8:16], uint64(value.generation))
	binary.LittleEndian.PutUint64(raw[16:24], uint64(value.reserved))
	binary.LittleEndian.PutUint64(raw[24:32], uint64(value.durable))
	size := cursorHeaderSize
	if value.checkFrom < value.checkTo {
		copy(raw[:8], rangeCursorMagic)
		binary.LittleEndian.PutUint64(raw[32:40], uint64(value.checkFrom))
		binary.LittleEndian.PutUint64(raw[40:48], uint64(value.checkTo))
		size = rangeCursorSize
	}
	binary.LittleEndian.PutUint32(raw[size-4:size], crc32.ChecksumIEEE(raw[:size-4]))
	_, err := file.WriteAt(raw[:size], (1+slot)*pageSize)
	return err
}

// publishCursor requires the writer lock. It writes the copy not holding the
// current cursor and syncs, so a torn write leaves the previous copy intact.
// When the cursor starts to carry an unchecked range it writes both copies,
// one after the other: a release that knows only version 2 then refuses the
// buffer instead of resuming at the older copy's reserved position, which
// would reuse positions.
func (b *Buffer) publishCursor(reserved, durable int64) error {
	next := cursor{reserved: reserved, durable: durable}
	if b.checkFrom < b.checkTo && b.checkTo > b.OverwrittenBefore() {
		next.checkFrom, next.checkTo = b.checkFrom, b.checkTo
	}
	copies := 1
	if next.checkFrom < next.checkTo && b.cursor.checkFrom == b.cursor.checkTo {
		copies = 2
	}
	for range copies {
		next.generation = b.cursor.generation + 1
		slot := 1 - b.slot
		if err := writeCursor(b.file, slot, next); err != nil {
			return err
		}
		if err := b.fileSync(b.file); err != nil {
			if b.fail(err) {
				// No other write may follow to make the buffer
				// changed, so have the owner sync it soon, as after
				// a failed write: the sync reports the failure.
				b.unsynced.Add(1)
				b.onFull()
			}
			return err
		}
		b.slot, b.cursor = slot, next
	}
	b.unsynced.Store(0)
	return nil
}

// RecordSize is the number of positions a record for an article of length
// bytes occupies.
func RecordSize(length int) int64 {
	return int64(length) + recordHeaderSize
}

// Fits reports whether one article of length bytes can fit in this cycbuff.
func (b *Buffer) Fits(length int) bool {
	return length > 0 && int64(length) <= b.capacity-recordHeaderSize
}

// Store appends an article as a single checksummed record. It is durable
// after the next Sync. A torn record after interruption reads as unavailable.
func (b *Buffer) Store(article []byte) (Token, error) {
	return b.StorePreserving(article, Token{})
}

// StorePreserving appends an article only if a still-retained protected record
// remains readable. A token in another buffer or an expired token has no effect.
func (b *Buffer) StorePreserving(article []byte, protected Token) (Token, error) {
	length := int64(len(article))
	if !b.Fits(len(article)) {
		return Token{}, fmt.Errorf("%w: length %d", ErrRecordDoesNotFit, length)
	}
	if err := b.failed(); err != nil {
		return Token{}, err
	}
	size := length + recordHeaderSize
	b.writer.Lock()
	defer b.writer.Unlock()

	position := b.end.Load()
	if position > math.MaxInt64-size {
		return Token{}, errors.New("buffer position exhausted")
	}
	next := position + size
	if protected.BufferID == b.id && protected.Position >= position-b.capacity &&
		protected.Position < next-b.capacity {
		available, err := b.Available(protected)
		if err != nil {
			return Token{}, err
		}
		if available {
			return Token{}, fmt.Errorf("%w without overwriting the superseded article", ErrRecordDoesNotFit)
		}
	}
	if next > b.cursor.reserved {
		// Persist the reservation before touching any previous article. Even
		// a partial overwrite then invalidates every token that was in its
		// way. The sync also makes every earlier record durable.
		reserved := next + min(b.reserve, math.MaxInt64-next)
		if err := b.publishCursor(reserved, position); err != nil {
			return Token{}, fmt.Errorf("reserve buffer position: %w", err)
		}
	}
	b.end.Store(next)

	record := make([]byte, size)
	copy(record[:8], recordMagic)
	binary.LittleEndian.PutUint64(record[8:16], uint64(position))
	binary.LittleEndian.PutUint64(record[16:24], uint64(length))
	copy(record[recordHeaderSize:], article)
	binary.LittleEndian.PutUint32(record[24:28], crc32.ChecksumIEEE(record[recordHeaderSize:]))
	offset := position % b.capacity
	first := min(size, b.capacity-offset)
	if err := b.writeAt(record[:first], dataStart+offset); err != nil {
		return Token{}, b.writeFailed(fmt.Errorf("write buffer article: %w", err))
	}
	if first < size {
		if err := b.writeAt(record[first:], dataStart); err != nil {
			return Token{}, b.writeFailed(fmt.Errorf("write wrapped buffer article: %w", err))
		}
	}
	if pending := b.unsynced.Add(size); b.syncBytes > 0 && pending >= b.syncBytes {
		b.onFull()
	}
	return Token{BufferID: b.id, Position: position, Length: length}, nil
}

func (b *Buffer) writeAt(p []byte, offset int64) error {
	if b.fileWrite != nil {
		_, err := b.fileWrite(b.file, p, offset)
		return err
	}
	_, err := b.file.WriteAt(p, offset)
	return err
}

// writeFailed requires the writer lock. It marks the buffer failed if err
// is permanent, and has the owner sync the buffer soon, so that the sync
// reports the failure. It returns err.
func (b *Buffer) writeFailed(err error) error {
	if admissionstate.Classify(err) != admissionstate.Permanent {
		return err
	}
	wrapped := fmt.Errorf("buffer write failed: %w", err)
	if b.failure.CompareAndSwap(nil, &wrapped) {
		b.unsynced.Add(1)
		b.onFull()
	}
	return err
}

// Read returns the unframed article identified by token. A writer may overwrite
// a record after the cursor check. Readers do not pin records.
func (b *Buffer) Read(token Token) ([]byte, error) {
	checksum, err := b.recordChecksum(token)
	if err != nil {
		return nil, err
	}
	return b.readPayload(token, checksum)
}

// Available reports whether the token currently reaches a retained record. It
// checks the record header, and verifies the payload of records that were not
// known to be durable when the buffer was opened.
func (b *Buffer) Available(token Token) (bool, error) {
	checksum, err := b.recordChecksum(token)
	if err == nil && token.Position < b.checkTo &&
		token.Position+recordHeaderSize+token.Length >= b.checkFrom {
		_, err = b.readPayload(token, checksum)
	}
	if errors.Is(err, ErrUnavailable) {
		return false, nil
	}
	return err == nil, err
}

func (b *Buffer) recordChecksum(token Token) (uint32, error) {
	end := b.end.Load()
	if token.BufferID != b.id || token.Position < 0 || token.Position < end-b.capacity || token.Position > end ||
		token.Length <= 0 || token.Length > b.capacity-recordHeaderSize {
		return 0, ErrUnavailable
	}
	size := token.Length + recordHeaderSize
	if size > end-token.Position {
		return 0, ErrUnavailable
	}
	var header [recordHeaderSize]byte
	if err := b.readAt(header[:], token.Position); err != nil {
		return 0, fmt.Errorf("read buffer record header: %w", err)
	}
	if string(header[:8]) != recordMagic || binary.LittleEndian.Uint64(header[8:16]) != uint64(token.Position) ||
		binary.LittleEndian.Uint64(header[16:24]) != uint64(token.Length) {
		return 0, ErrUnavailable
	}

	return binary.LittleEndian.Uint32(header[24:28]), nil
}

func (b *Buffer) readPayload(token Token, checksum uint32) ([]byte, error) {
	article := make([]byte, token.Length)
	if err := b.readAt(article, token.Position+recordHeaderSize); err != nil {
		return nil, fmt.Errorf("read buffer article: %w", err)
	}
	if checksum != crc32.ChecksumIEEE(article) {
		return nil, ErrUnavailable
	}
	return article, nil
}

func (b *Buffer) readAt(dst []byte, position int64) error {
	offset := position % b.capacity
	first := min(int64(len(dst)), b.capacity-offset)
	if _, err := b.file.ReadAt(dst[:first], dataStart+offset); err != nil {
		return err
	}
	if first == int64(len(dst)) {
		return nil
	}
	_, err := b.file.ReadAt(dst[first:], dataStart)
	return err
}

// Changed reports whether articles were stored since the last sync.
func (b *Buffer) Changed() bool {
	return b.unsynced.Load() != 0
}

// Sync makes every article stored before the call durable. It does not block
// concurrent appends. After a failed sync the buffer refuses further appends,
// because the kernel may already have dropped the unwritten pages, and Sync
// only returns that failure. After a permanent write failure Sync still
// syncs the records written before, then returns the write failure. After
// Close, which synced the buffer, it does nothing.
func (b *Buffer) Sync() error {
	b.syncer.Lock()
	defer b.syncer.Unlock()
	if b.syncFailed.Load() {
		// Nothing was stored since the failure, so the buffer is
		// unchanged once its owner has been told.
		b.unsynced.Store(0)
		return b.failed()
	}
	if b.closed {
		return nil
	}
	b.unsynced.Store(0)
	started := time.Now()
	err := b.fileSync(b.file)
	took := time.Since(started)
	b.syncs.Add(1)
	b.syncNanos.Add(int64(took))
	b.syncDurations.Observe(took)
	if err != nil {
		b.fail(err)
		return err
	}
	return b.failed()
}

// SyncStats reports how often the buffer's data has been synced to disk since
// it was opened, the total time those syncs took, and the time of each.
type SyncStats struct {
	Syncs     int64
	Time      time.Duration
	Durations latency.Snapshot
}

func (b *Buffer) SyncStats() SyncStats {
	return SyncStats{Syncs: b.syncs.Load(), Time: time.Duration(b.syncNanos.Load()), Durations: b.syncDurations.Snapshot()}
}

func (b *Buffer) kickFlusher() {
	select {
	case b.kick <- struct{}{}:
	default:
	}
}

func (b *Buffer) flush(interval time.Duration) {
	defer close(b.stopped)
	var ticks <-chan time.Time
	if interval > 0 {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		ticks = ticker.C
	}
	for {
		select {
		case <-b.stop:
			return
		case <-ticks:
		case <-b.kick:
		}
		if b.unsynced.Load() != 0 {
			// A failure is recorded for the next append and Close.
			_ = b.Sync()
		}
	}
}

// fail records a failed sync. It reports whether the buffer had not
// failed before.
func (b *Buffer) fail(err error) bool {
	wrapped := fmt.Errorf("buffer sync failed: %w", err)
	first := b.failure.CompareAndSwap(nil, &wrapped)
	b.syncFailed.Store(true)
	return first
}

func (b *Buffer) failed() error {
	if err := b.failure.Load(); err != nil {
		return *err
	}
	return nil
}

// Close stops the background sync, flushes the cycbuff, records the exact end
// so a clean restart keeps every retained article, and releases its file lock.
func (b *Buffer) Close() error {
	var err error
	b.closeOnce.Do(func() {
		close(b.stop)
		<-b.stopped
		b.syncer.Lock()
		defer b.syncer.Unlock()
		b.writer.Lock()
		defer b.writer.Unlock()
		err = b.failed()
		if err == nil {
			end := b.end.Load()
			err = b.publishCursor(end, end)
		}
		b.closed = true
		err = errors.Join(err, b.file.Close())
	})
	return err
}
