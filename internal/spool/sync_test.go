package spool

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func createBuffer(t *testing.T, size int64) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.cycbuff")
	if err := Create(path, size); err != nil {
		t.Fatal(err)
	}
	return path
}

func openWith(t *testing.T, path string, options Options) *Buffer {
	t.Helper()
	buffer, err := OpenWithOptions(path, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = buffer.Close() })
	return buffer
}

func store(t *testing.T, buffer *Buffer, article []byte) Token {
	t.Helper()
	token, err := buffer.Store(article)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// snapshot copies the file as the page cache holds it, which is what a
// process crash leaves behind, without the cursor that Close would write.
func snapshot(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(t.TempDir(), "crashed.cycbuff")
	if err := os.WriteFile(copied, data, 0600); err != nil {
		t.Fatal(err)
	}
	return copied
}

func TestAppendsShareOneReservation(t *testing.T) {
	path := createBuffer(t, 1<<20)
	buffer := openWith(t, path, Options{Reserve: 32 << 10, SyncInterval: -1, SyncBytes: -1})
	start := buffer.cursor.generation
	article := bytes.Repeat([]byte{'x'}, 1000)
	for range 100 {
		store(t, buffer, article)
	}
	// About 100 KiB of records at 32 KiB per reservation.
	if cursors := buffer.cursor.generation - start; cursors < 3 || cursors > 5 {
		t.Fatalf("100 appends wrote %d cursors; want one per 32 KiB reservation", cursors)
	}
}

func TestZeroReserveWritesACursorPerAppend(t *testing.T) {
	path := createBuffer(t, 1<<20)
	buffer := openWith(t, path, Options{Reserve: -1, SyncInterval: -1, SyncBytes: -1})
	start := buffer.cursor.generation
	for range 10 {
		store(t, buffer, []byte("article"))
	}
	if cursors := buffer.cursor.generation - start; cursors != 10 {
		t.Fatalf("10 appends without a reservation wrote %d cursors", cursors)
	}
}

func TestCrashResumesAtTheReservation(t *testing.T) {
	path := createBuffer(t, 3*pageSize+64<<10)
	buffer := openWith(t, path, Options{Reserve: 2 << 10, SyncInterval: -1, SyncBytes: -1})
	article := bytes.Repeat([]byte{'a'}, 100)
	var tokens []Token
	for range 10 {
		tokens = append(tokens, store(t, buffer, article))
	}
	reserved := buffer.cursor.reserved
	if end := buffer.end.Load(); reserved <= end {
		t.Fatalf("reservation %d does not run ahead of the end %d", reserved, end)
	}

	crashed, err := Open(snapshot(t, path))
	if err != nil {
		t.Fatal(err)
	}
	defer crashed.Close()
	for _, token := range tokens {
		got, err := crashed.Read(token)
		if err != nil || !bytes.Equal(got, article) {
			t.Fatalf("Read(%+v) after crash = %q, %v", token, got, err)
		}
	}
	next := store(t, crashed, article)
	if next.Position != reserved {
		t.Fatalf("first append after crash at %d; want the reserved position %d", next.Position, reserved)
	}
}

func TestCrashInvalidatesTokensTheReservationCouldOverwrite(t *testing.T) {
	const capacity = 8 << 10
	path := createBuffer(t, 3*pageSize+capacity)
	buffer := openWith(t, path, Options{Reserve: 512, SyncInterval: -1, SyncBytes: -1})
	article := bytes.Repeat([]byte{'b'}, 100)
	var tokens []Token
	for range 100 { // About 1.5 wraps.
		tokens = append(tokens, store(t, buffer, article))
	}
	reserved := buffer.cursor.reserved

	crashed, err := Open(snapshot(t, path))
	if err != nil {
		t.Fatal(err)
	}
	defer crashed.Close()
	for _, token := range tokens {
		_, err := crashed.Read(token)
		reachable := token.Position >= reserved-capacity
		if reachable && err != nil {
			t.Fatalf("token %d after crash: %v; want readable", token.Position, err)
		}
		if !reachable && !errors.Is(err, ErrUnavailable) {
			t.Fatalf("token %d before the reserved window read %v; want unavailable", token.Position, err)
		}
	}
}

func TestCrashVerifiesUnsyncedPayloads(t *testing.T) {
	path := createBuffer(t, 1<<20)
	buffer := openWith(t, path, Options{Reserve: 64 << 10, SyncInterval: -1, SyncBytes: -1})
	first := store(t, buffer, []byte("first article"))
	middle := store(t, buffer, []byte("article whose payload never reached the disk"))
	store(t, buffer, []byte("last article"))

	copied := snapshot(t, path)
	file, err := os.OpenFile(copied, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteAt(make([]byte, 8), dataStart+middle.Position+recordHeaderSize+4); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	crashed, err := Open(copied)
	if err != nil {
		t.Fatal(err)
	}
	defer crashed.Close()
	if available, err := crashed.Available(middle); available || err != nil {
		t.Fatalf("Available(torn middle record) = %v, %v; want false", available, err)
	}
	if available, err := crashed.Available(first); !available || err != nil {
		t.Fatalf("Available(first) = %v, %v; want true", available, err)
	}
}

func TestCleanCloseKeepsTheExactEnd(t *testing.T) {
	path := createBuffer(t, 1<<20)
	buffer, err := OpenWithOptions(path, Options{Reserve: 64 << 10})
	if err != nil {
		t.Fatal(err)
	}
	token := store(t, buffer, []byte("article"))
	end := buffer.end.Load()
	if err := buffer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := buffer.Close(); err != nil {
		t.Fatalf("second Close = %v", err)
	}
	reopened := openWith(t, path, Options{})
	if reopened.end.Load() != end {
		t.Fatalf("reopened end = %d; want %d", reopened.end.Load(), end)
	}
	if got, err := reopened.Read(token); err != nil || string(got) != "article" {
		t.Fatalf("Read after clean close = %q, %v", got, err)
	}
}

func TestLegacyCursorsStillOpen(t *testing.T) {
	path := createBuffer(t, 1<<20)
	buffer := openWith(t, path, Options{Reserve: -1})
	first := store(t, buffer, []byte("legacy one"))
	second := store(t, buffer, []byte("legacy two"))
	end := buffer.end.Load()
	if err := buffer.Close(); err != nil {
		t.Fatal(err)
	}

	// Rewrite both copies in the version 1 layout an older release wrote.
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	for slot, value := range []int64{first.Position + recordHeaderSize + first.Length, end} {
		var raw [cursorHeaderSize]byte
		copy(raw[:8], legacyCursorMagic)
		binary.LittleEndian.PutUint64(raw[8:16], uint64(value))
		binary.LittleEndian.PutUint32(raw[16:20], crc32.ChecksumIEEE(raw[:16]))
		if _, err := file.WriteAt(raw[:], int64(1+slot)*pageSize); err != nil {
			t.Fatal(err)
		}
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	reopened := openWith(t, path, Options{})
	if reopened.end.Load() != end {
		t.Fatalf("legacy end = %d; want %d", reopened.end.Load(), end)
	}
	for _, token := range []Token{first, second} {
		if _, err := reopened.Read(token); err != nil {
			t.Fatalf("Read legacy token %d: %v", token.Position, err)
		}
	}
	next := store(t, reopened, []byte("after upgrade"))
	if next.Position != end || reopened.cursor.generation != 1 {
		t.Fatalf("append after upgrade at %d with cursor generation %d", next.Position, reopened.cursor.generation)
	}
}

func TestSizeTriggerSyncsInTheBackground(t *testing.T) {
	path := createBuffer(t, 1<<20)
	buffer := openWith(t, path, Options{Reserve: 512 << 10, SyncInterval: -1, SyncBytes: 4 << 10})
	store(t, buffer, []byte("reserve first"))
	for range 10 {
		store(t, buffer, bytes.Repeat([]byte{'c'}, 1000))
	}
	deadline := time.Now().Add(5 * time.Second)
	for buffer.unsynced.Load() >= 4<<10 {
		if time.Now().After(deadline) {
			t.Fatalf("%d unsynced bytes remain past the 4 KiB trigger", buffer.unsynced.Load())
		}
		time.Sleep(time.Millisecond)
	}
}

func TestIntervalSyncsInTheBackground(t *testing.T) {
	path := createBuffer(t, 1<<20)
	buffer := openWith(t, path, Options{Reserve: 512 << 10, SyncInterval: 10 * time.Millisecond, SyncBytes: -1})
	store(t, buffer, []byte("reserve first"))
	store(t, buffer, []byte("waits for the timer"))
	deadline := time.Now().Add(5 * time.Second)
	for buffer.unsynced.Load() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("interval sync did not run")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestFailedSyncRefusesAppends(t *testing.T) {
	path := createBuffer(t, 1<<20)
	buffer := openWith(t, path, Options{SyncInterval: -1, SyncBytes: -1})
	buffer.fail(errors.New("injected I/O error"))
	if _, err := buffer.Store([]byte("article")); err == nil {
		t.Fatal("Store after a failed sync succeeded")
	}
	if err := buffer.Sync(); err == nil {
		t.Fatal("Sync after a failed sync succeeded")
	}
}
