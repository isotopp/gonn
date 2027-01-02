package spool_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/isotopp/gonn/internal/spool"
)

func TestMIMECrosspostSurvivesReopen(t *testing.T) {
	path := newBufferFile(t, 16384)
	buffer := openBuffer(t, path)
	article := []byte("Message-ID: <crosspost@example.net>\r\nNewsgroups: local.one,local.two\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n" +
		"\r\naMOpbGxvCg==\r\n")
	token := storeArticle(t, buffer, article)
	if err := buffer.Close(); err != nil {
		t.Fatal(err)
	}
	buffer = openBuffer(t, path)
	defer buffer.Close()
	checkArticle(t, buffer, token, article)
}

func newBufferFile(t *testing.T, size int64) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.cycbuff")
	if err := spool.Create(path, size); err != nil {
		t.Fatal(err)
	}
	return path
}

func openBuffer(t *testing.T, path string) *spool.Buffer {
	t.Helper()
	buffer, err := spool.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return buffer
}

func storeArticle(t *testing.T, buffer *spool.Buffer, article []byte) spool.Token {
	t.Helper()
	token, err := buffer.Store(article)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func checkArticle(t *testing.T, buffer *spool.Buffer, token spool.Token, want []byte) {
	t.Helper()
	got, err := buffer.Read(token)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("Read(%+v) = %q, %v, want %q", token, got, err, want)
	}
}

func TestWrapExpiresOldTokenAtTheSameFileOffset(t *testing.T) {
	// The spool has 256 bytes of record space, so exactly four equal-sized
	// records fit before the fifth uses the first one's physical offset.
	path := newBufferFile(t, 3*4096+256)
	buffer := openBuffer(t, path)
	first := storeArticle(t, buffer, bytes.Repeat([]byte{'a'}, 36))
	secondBody := bytes.Repeat([]byte{'b'}, 36)
	second := storeArticle(t, buffer, secondBody)
	storeArticle(t, buffer, bytes.Repeat([]byte{'c'}, 36))
	storeArticle(t, buffer, bytes.Repeat([]byte{'d'}, 36))

	replacementBody := bytes.Repeat([]byte{'e'}, 36)
	replacement := storeArticle(t, buffer, replacementBody)
	if err := buffer.Close(); err != nil {
		t.Fatal(err)
	}
	buffer = openBuffer(t, path)
	defer buffer.Close()
	if _, err := buffer.Read(first); !errors.Is(err, spool.ErrUnavailable) {
		t.Fatalf("reading an overwritten token returned %v", err)
	}
	checkArticle(t, buffer, second, secondBody)
	checkArticle(t, buffer, replacement, replacementBody)
}

func TestReopenRecoversAfterAnIncompleteTail(t *testing.T) {
	path := newBufferFile(t, 16384)
	buffer := openBuffer(t, path)
	earlier := []byte("previous complete article")
	first := storeArticle(t, buffer, earlier)
	tail := storeArticle(t, buffer, []byte("article interrupted during its write"))
	if err := buffer.Close(); err != nil {
		t.Fatal(err)
	}

	// Model an interrupted payload write after the cursor and record header
	// reached disk. The file stays at its preallocated length.
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteAt(make([]byte, 12), 3*4096+tail.Position+28+7); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	buffer = openBuffer(t, path)
	defer buffer.Close()
	checkArticle(t, buffer, first, earlier)
	if _, err := buffer.Read(tail); !errors.Is(err, spool.ErrUnavailable) {
		t.Fatalf("reading an incomplete tail returned %v", err)
	}
	if available, err := buffer.Available(tail); available || err != nil {
		t.Fatalf("availability of incomplete tail = %v, %v; want unavailable", available, err)
	}
	after := []byte("first complete article after restart")
	next := storeArticle(t, buffer, after)
	checkArticle(t, buffer, next, after)
	checkArticle(t, buffer, first, earlier)
}

func TestRecordSpansWrapWithoutExpiringUntouchedArticle(t *testing.T) {
	path := newBufferFile(t, 3*4096+256)
	buffer := openBuffer(t, path)
	defer buffer.Close()
	first := storeArticle(t, buffer, bytes.Repeat([]byte{'a'}, 36))
	secondBody := bytes.Repeat([]byte{'b'}, 36)
	second := storeArticle(t, buffer, secondBody)
	storeArticle(t, buffer, bytes.Repeat([]byte{'c'}, 36))

	straddlingBody := bytes.Repeat([]byte{'d'}, 62)
	straddling := storeArticle(t, buffer, straddlingBody)
	if _, err := buffer.Read(first); !errors.Is(err, spool.ErrUnavailable) {
		t.Fatalf("reading a partially overwritten token returned %v", err)
	}
	checkArticle(t, buffer, second, secondBody)
	checkArticle(t, buffer, straddling, straddlingBody)
}

// End is the position the next record starts at. It grows by each record
// and its 28-byte header, and a clean reopen resumes there.
func TestEndIsTheNextRecordPosition(t *testing.T) {
	path := newBufferFile(t, 16384)
	buffer := openBuffer(t, path)
	if end := buffer.End(); end != 0 {
		t.Fatalf("new buffer end = %d", end)
	}
	storeArticle(t, buffer, bytes.Repeat([]byte("a"), 100))
	if size := spool.RecordSize(100); size != 128 {
		t.Fatalf("record size of a 100-byte article = %d; want 128", size)
	}
	if end := buffer.End(); end != 128 {
		t.Fatalf("end after a 100-byte article = %d; want 128", end)
	}
	if err := buffer.Close(); err != nil {
		t.Fatal(err)
	}
	buffer = openBuffer(t, path)
	defer buffer.Close()
	if end := buffer.End(); end != 128 {
		t.Fatalf("end after reopen = %d; want 128", end)
	}
	if token := storeArticle(t, buffer, []byte("b")); token.Position != 128 {
		t.Fatalf("next record at %d; want 128", token.Position)
	}
}
