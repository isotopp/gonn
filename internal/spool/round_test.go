package spool_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/spool"
)

// A buffer opened for a sync round is synced by the round, not by itself.
// These tests use the exported API only.

func newRoundBuffer(t *testing.T, options spool.Options) *spool.Buffer {
	t.Helper()
	path := filepath.Join(t.TempDir(), "round.cycbuff")
	if err := spool.Create(path, 1<<20); err != nil {
		t.Fatal(err)
	}
	buffer, err := spool.OpenWithOptions(path, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = buffer.Close() })
	return buffer
}

func TestBufferWithKickStartsNoFlusher(t *testing.T) {
	var kicks atomic.Int64
	buffer := newRoundBuffer(t, spool.Options{
		Reserve: 512 << 10, SyncInterval: time.Millisecond, SyncBytes: 1 << 20,
		Kick: func() { kicks.Add(1) },
	})
	if buffer.Changed() {
		t.Fatal("a freshly opened buffer reports changed")
	}
	if _, err := buffer.Store([]byte("waits for the round")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond) // Fifty intervals of a flusher, had it started.
	if syncs := buffer.SyncStats().Syncs; syncs != 0 {
		t.Fatalf("buffer opened for a round synced itself %d times", syncs)
	}
	if !buffer.Changed() {
		t.Fatal("buffer with an unsynced article reports unchanged")
	}
	if kicks.Load() != 0 {
		t.Fatalf("buffer kicked %d times below its sync bytes", kicks.Load())
	}
	if err := buffer.Sync(); err != nil {
		t.Fatal(err)
	}
	if buffer.Changed() {
		t.Fatal("buffer reports changed after Sync")
	}
	if syncs := buffer.SyncStats().Syncs; syncs != 1 {
		t.Fatalf("Sync counted %d syncs; want 1", syncs)
	}
}

func TestSyncBytesKickInsteadOfSyncing(t *testing.T) {
	var kicks atomic.Int64
	buffer := newRoundBuffer(t, spool.Options{
		Reserve: 512 << 10, SyncInterval: -1, SyncBytes: 4 << 10,
		Kick: func() { kicks.Add(1) },
	})
	article := bytes.Repeat([]byte{'k'}, 1000)
	for range 3 {
		if _, err := buffer.Store(article); err != nil {
			t.Fatal(err)
		}
	}
	if kicks.Load() != 0 {
		t.Fatalf("kicked %d times below 4 KiB", kicks.Load())
	}
	for range 2 {
		if _, err := buffer.Store(article); err != nil {
			t.Fatal(err)
		}
	}
	if kicks.Load() == 0 {
		t.Fatal("passing 4 KiB did not kick")
	}
	time.Sleep(20 * time.Millisecond)
	if syncs := buffer.SyncStats().Syncs; syncs != 0 {
		t.Fatalf("passing the sync bytes synced the buffer %d times; want only a kick", syncs)
	}
	if err := buffer.Sync(); err != nil {
		t.Fatal(err)
	}
	before := kicks.Load()
	if _, err := buffer.Store(article); err != nil {
		t.Fatal(err)
	}
	if kicks.Load() != before {
		t.Fatal("an append after Sync kicked again below the sync bytes")
	}
}

func TestBufferWithoutKickKeepsItsFlusher(t *testing.T) {
	buffer := newRoundBuffer(t, spool.Options{Reserve: 512 << 10, SyncInterval: 5 * time.Millisecond, SyncBytes: -1})
	if _, err := buffer.Store([]byte("synced by the buffer's own flusher")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for buffer.Changed() || buffer.SyncStats().Syncs == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the buffer's own flusher did not sync it")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestFailedRoundSyncRefusesWrites(t *testing.T) {
	injected := errors.New("injected I/O error")
	var failing atomic.Bool
	buffer := newRoundBuffer(t, spool.Options{
		Reserve: 512 << 10, SyncInterval: -1, SyncBytes: -1, Kick: func() {},
		FileSync: func(file *os.File) error {
			if failing.Load() {
				return injected
			}
			return file.Sync()
		},
	})
	if _, err := buffer.Store([]byte("article")); err != nil {
		t.Fatal(err)
	}
	failing.Store(true)
	if err := buffer.Sync(); !errors.Is(err, injected) {
		t.Fatalf("Sync = %v; want the injected error", err)
	}
	failing.Store(false)
	if _, err := buffer.Store([]byte("after the failure")); !errors.Is(err, injected) {
		t.Fatalf("Store after a failed sync = %v; want the sync error", err)
	}
	if err := buffer.Sync(); !errors.Is(err, injected) {
		t.Fatalf("Sync after a failed sync = %v; want the sync error again", err)
	}
}

func TestSyncAfterCloseSyncsNothing(t *testing.T) {
	var syncs atomic.Int64
	buffer := newRoundBuffer(t, spool.Options{
		Reserve: 512 << 10, SyncInterval: -1, SyncBytes: -1, Kick: func() {},
		FileSync: func(file *os.File) error { syncs.Add(1); return file.Sync() },
	})
	if _, err := buffer.Store([]byte("article")); err != nil {
		t.Fatal(err)
	}
	if err := buffer.Close(); err != nil {
		t.Fatal(err)
	}
	before := syncs.Load()
	if buffer.Changed() {
		t.Fatal("a closed buffer reports changed")
	}
	if err := buffer.Sync(); err != nil {
		t.Fatalf("Sync after Close = %v; want nil, Close synced the buffer", err)
	}
	if syncs.Load() != before {
		t.Fatal("Sync after Close synced the file")
	}
}

// A round may sync a buffer while storage closes it, for example when a
// removed buffer is closed; the two must not race.
func TestSyncConcurrentWithClose(t *testing.T) {
	buffer := newRoundBuffer(t, spool.Options{Reserve: 512 << 10, SyncInterval: -1, SyncBytes: -1, Kick: func() {}})
	if _, err := buffer.Store([]byte("article")); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var syncErr error
	wg.Go(func() { syncErr = buffer.Sync() })
	if err := buffer.Close(); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if syncErr != nil {
		t.Fatalf("Sync during Close = %v", syncErr)
	}
}
