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

	"golang.org/x/sys/unix"
)

const (
	// Put the immutable header and the two cursor copies on separate pages.
	pageSize         = 4096
	dataStart        = 3 * pageSize
	fileHeaderSize   = 36
	cursorHeaderSize = 20
	recordHeaderSize = 28

	fileMagic   = "GONNCYC1"
	cursorMagic = "GONNCUR1"
	recordMagic = "GONNREC1"
)

// ErrUnavailable means the token no longer resolves to a complete article.
var ErrUnavailable = errors.New("cycbuff article unavailable")

// ErrRecordDoesNotFit identifies an article that cannot fit in one cycbuff.
var ErrRecordDoesNotFit = errors.New("article does not fit in cycbuff")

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

// Buffer is a cyclic file open for one writer and concurrent readers.
type Buffer struct {
	file     *os.File
	id       [16]byte
	capacity int64
	// The last two persisted cursor positions can include interrupted writes.
	recoveredEnds [2]int64

	// Serialize appends and syncs. A reader checks the published cursor before
	// reading the record and never takes the writer lock.
	writer sync.Mutex
	slot   int64
	end    atomic.Int64
}

// Create preallocates a new cycbuff of the given total file size in bytes.
func Create(path string, size int64) (err error) {
	if size <= dataStart+recordHeaderSize {
		return fmt.Errorf("cycbuff size %d is too small", size)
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
		return fmt.Errorf("preallocate cycbuff %q: %w", path, err)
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
	if err := writeCursor(file, 0, 0); err != nil {
		return err
	}
	return file.Sync()
}

// Open finds the latest complete cursor without scanning retained articles.
func Open(path string) (*Buffer, error) {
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
		return nil, fmt.Errorf("lock cycbuff %q: %w", path, err)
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
	first, firstOK := readCursor(file, 0)
	second, secondOK := readCursor(file, 1)
	if !firstOK && !secondOK {
		return nil, fmt.Errorf("%w: invalid cursors", ErrInvalidFile)
	}
	buffer := &Buffer{
		file: file, id: [16]byte(header[8:24]), capacity: size - dataStart,
		recoveredEnds: [2]int64{first, second},
	}
	if secondOK && (!firstOK || second > first) {
		buffer.slot = 1
		buffer.end.Store(second)
	} else {
		buffer.end.Store(first)
	}
	ok = true
	return buffer, nil
}

// ID identifies this incarnation of the cycbuff in storage tokens.
func (b *Buffer) ID() [16]byte { return b.id }

// Size is the preallocated file size, including its headers.
func (b *Buffer) Size() int64 {
	return b.capacity + dataStart
}

func readCursor(file *os.File, slot int64) (int64, bool) {
	var cursor [cursorHeaderSize]byte
	if _, err := file.ReadAt(cursor[:], (1+slot)*pageSize); err != nil {
		return 0, false
	}
	end := binary.LittleEndian.Uint64(cursor[8:16])
	ok := string(cursor[:8]) == cursorMagic && end <= math.MaxInt64 &&
		binary.LittleEndian.Uint32(cursor[16:]) == crc32.ChecksumIEEE(cursor[:16])
	return int64(end), ok
}

func writeCursor(file *os.File, slot, end int64) error {
	var cursor [cursorHeaderSize]byte
	copy(cursor[:8], cursorMagic)
	binary.LittleEndian.PutUint64(cursor[8:16], uint64(end))
	binary.LittleEndian.PutUint32(cursor[16:], crc32.ChecksumIEEE(cursor[:16]))
	_, err := file.WriteAt(cursor[:], (1+slot)*pageSize)
	return err
}

// Fits reports whether one article of length bytes can fit in this cycbuff.
func (b *Buffer) Fits(length int) bool {
	return length > 0 && int64(length) <= b.capacity-recordHeaderSize
}

// Store appends an article as a single checksummed record. Sync makes the most
// recent body durable. A torn record after interruption reads as unavailable.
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
	size := length + recordHeaderSize
	b.writer.Lock()
	defer b.writer.Unlock()

	position := b.end.Load()
	if position > math.MaxInt64-size {
		return Token{}, errors.New("cycbuff position exhausted")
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
	slot := 1 - b.slot
	if err := writeCursor(b.file, slot, next); err != nil {
		return Token{}, fmt.Errorf("reserve cycbuff position: %w", err)
	}
	// Persist the reservation before touching any previous article. Even a
	// partial overwrite then invalidates every token that was in its way.
	if err := b.file.Sync(); err != nil {
		return Token{}, fmt.Errorf("sync cycbuff reservation: %w", err)
	}
	b.slot = slot
	b.end.Store(next)

	record := make([]byte, size)
	copy(record[:8], recordMagic)
	binary.LittleEndian.PutUint64(record[8:16], uint64(position))
	binary.LittleEndian.PutUint64(record[16:24], uint64(length))
	copy(record[recordHeaderSize:], article)
	binary.LittleEndian.PutUint32(record[24:28], crc32.ChecksumIEEE(record[recordHeaderSize:]))
	offset := position % b.capacity
	first := min(size, b.capacity-offset)
	if _, err := b.file.WriteAt(record[:first], dataStart+offset); err != nil {
		return Token{}, fmt.Errorf("write cycbuff article: %w", err)
	}
	if first < size {
		if _, err := b.file.WriteAt(record[first:], dataStart); err != nil {
			return Token{}, fmt.Errorf("write wrapped cycbuff article: %w", err)
		}
	}
	return Token{BufferID: b.id, Position: position, Length: length}, nil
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
// checks the record header, and verifies the payload around the recovered
// cursor where a write may have been interrupted.
func (b *Buffer) Available(token Token) (bool, error) {
	checksum, err := b.recordChecksum(token)
	if err == nil {
		end := token.Position + recordHeaderSize + token.Length
		if end == b.recoveredEnds[0] || end == b.recoveredEnds[1] {
			_, err = b.readPayload(token, checksum)
		}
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
		return 0, fmt.Errorf("read cycbuff record header: %w", err)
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
		return nil, fmt.Errorf("read cycbuff article: %w", err)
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

// Sync flushes the latest article to disk.
func (b *Buffer) Sync() error {
	b.writer.Lock()
	defer b.writer.Unlock()
	return b.file.Sync()
}

// Close flushes the cycbuff and releases its file lock.
func (b *Buffer) Close() error {
	b.writer.Lock()
	defer b.writer.Unlock()
	return errors.Join(b.file.Sync(), b.file.Close())
}
