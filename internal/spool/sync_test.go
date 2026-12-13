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

// tornSnapshot stores three records, copies the file as a crash leaves it,
// and damages the payload of the middle record in the copy. It returns the
// copy and the three tokens.
func tornSnapshot(t *testing.T, size int64, payload int) (string, [3]Token) {
	t.Helper()
	path := createBuffer(t, size)
	buffer := openWith(t, path, Options{Reserve: 4 << 10, SyncInterval: -1, SyncBytes: -1})
	var tokens [3]Token
	for i := range tokens {
		tokens[i] = store(t, buffer, bytes.Repeat([]byte{byte('a' + i)}, payload))
	}
	copied := snapshot(t, path)
	file, err := os.OpenFile(copied, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteAt(make([]byte, 8), dataStart+tokens[1].Position+recordHeaderSize+4); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return copied, tokens
}

func expectAvailable(t *testing.T, buffer *Buffer, token Token, want bool) {
	t.Helper()
	if available, err := buffer.Available(token); available != want || err != nil {
		t.Fatalf("Available(record at %d) = %v, %v; want %v", token.Position, available, err, want)
	}
}

// newestCursorMagic returns the magic of the cursor copy a reopen would use.
func newestCursorMagic(t *testing.T, path string) string {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	slot, _, found := recoverCursor(file)
	if !found {
		t.Fatal("no valid cursor")
	}
	var magic [8]byte
	if _, err := file.ReadAt(magic[:], (1+slot)*pageSize); err != nil {
		t.Fatal(err)
	}
	return string(magic[:])
}

// cursorMagics returns the magic of both cursor copies.
func cursorMagics(t *testing.T, path string) [2]string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return [2]string{string(data[pageSize : pageSize+8]), string(data[2*pageSize : 2*pageSize+8])}
}

// A crash can leave a torn record that no sync repairs. A clean close
// after the crash must not make it look whole again: the records written
// before the crash stay checked across any number of restarts, while the
// buffer keeps accepting and serving new records. Both cursor copies carry
// the range, so a release that cannot read it refuses the buffer instead of
// resuming at an older copy's position.
func TestCleanCloseKeepsTornRecordsUnavailable(t *testing.T) {
	path, tokens := tornSnapshot(t, 1<<20, 40)
	var written Token
	for restart := range 3 {
		buffer, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		expectAvailable(t, buffer, tokens[0], true)
		expectAvailable(t, buffer, tokens[1], false)
		expectAvailable(t, buffer, tokens[2], true)
		if restart == 0 {
			written = store(t, buffer, []byte("filed after the crash"))
		}
		expectAvailable(t, buffer, written, true)
		if got, err := buffer.Read(written); err != nil || string(got) != "filed after the crash" {
			t.Fatalf("Read(record filed after the crash) = %q, %v", got, err)
		}
		if err := buffer.Close(); err != nil {
			t.Fatal(err)
		}
		for slot, magic := range cursorMagics(t, path) {
			if magic != rangeCursorMagic {
				t.Fatalf("cursor %d magic after restart %d = %q; want %q", slot, restart, magic, rangeCursorMagic)
			}
		}
	}
}

// Once the ring has overwritten every record a crash left unchecked, the
// cursor goes back to the version without a range, which older releases
// can open.
func TestUncheckedRangeEndsOnceOverwritten(t *testing.T) {
	path, tokens := tornSnapshot(t, dataStart+16<<10, 1000)
	buffer, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	expectAvailable(t, buffer, tokens[1], false)
	for buffer.OverwrittenBefore() < buffer.checkTo {
		store(t, buffer, bytes.Repeat([]byte("w"), 1000))
	}
	if err := buffer.Close(); err != nil {
		t.Fatal(err)
	}
	if magic := newestCursorMagic(t, path); magic != cursorMagic {
		t.Fatalf("cursor magic = %q; want %q", magic, cursorMagic)
	}
	reopened := openWith(t, path, Options{})
	if reopened.checkFrom != reopened.checkTo {
		t.Fatalf("unchecked range = [%d, %d); want empty", reopened.checkFrom, reopened.checkTo)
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
	// The two legacy ends differ, so the records between them are checked:
	// the first update writes that range into both copies.
	next := store(t, reopened, []byte("after upgrade"))
	if next.Position != end || reopened.cursor.generation != 2 {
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
