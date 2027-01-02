//go:build gonnfaults

package faults_test

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/faults"
)

// lockedBuffer is a log destination safe for concurrent writes.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// captureLog sends the default logger's output to the returned buffer
// until the test ends.
func captureLog(t *testing.T) *lockedBuffer {
	t.Helper()
	log := &lockedBuffer{}
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(log, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return log
}

func hashResult(hash func()) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		hash()
		close(done)
	}()
	return done
}

func TestHashHoldLastsUntilTheFaultIsLifted(t *testing.T) {
	dir := t.TempDir()
	set := faults.Open(dir)
	writeFaults(t, dir, "hash hold")
	done := hashResult(set.PasswordHash())
	select {
	case <-done:
		t.Fatal("held hash returned")
	case <-time.After(200 * time.Millisecond):
	}
	writeFaults(t, dir)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("hash still held after the fault was lifted")
	}
}

func TestHashSlowDelaysEachHash(t *testing.T) {
	dir := t.TempDir()
	set := faults.Open(dir)
	hash := set.PasswordHash()
	writeFaults(t, dir, "hash slow 300ms")
	started := time.Now()
	hash()
	if took := time.Since(started); took < 300*time.Millisecond {
		t.Fatalf("slowed hash took %s; want at least 300ms", took)
	}
	writeFaults(t, dir)
	started = time.Now()
	hash()
	if took := time.Since(started); took > 100*time.Millisecond {
		t.Fatalf("hash took %s with no fault", took)
	}
}

func TestEveryHashIsCountedInTheLog(t *testing.T) {
	log := captureLog(t)
	dir := t.TempDir()
	hash := faults.Open(dir).PasswordHash()
	hash()
	hash()
	writeFaults(t, dir, "hash slow 1ms")
	hash()
	text := log.String()
	for n := 1; n <= 3; n++ {
		if want := "msg=\"password hash started\" count=" + string(rune('0'+n)); !strings.Contains(text, want) {
			t.Fatalf("log lacks %q:\n%s", want, text)
		}
	}
	if strings.Count(text, "password hash started") != 3 {
		t.Fatalf("want three hash lines:\n%s", text)
	}
}

func TestInvalidHashFaultsAreIgnored(t *testing.T) {
	log := captureLog(t)
	dir := t.TempDir()
	hash := faults.Open(dir).PasswordHash()
	writeFaults(t, dir, "hash slow", "hash slow -1s", "hash slow soon", "hash stop")
	started := time.Now()
	hash()
	if took := time.Since(started); took > 100*time.Millisecond {
		t.Fatalf("hash took %s with only invalid faults", took)
	}
	if n := strings.Count(log.String(), "fault file line ignored"); n != 4 {
		t.Fatalf("%d lines ignored; want 4:\n%s", n, log.String())
	}
}
