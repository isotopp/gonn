package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/outbound"
	"github.com/isotopp/gonn/internal/spool"
	"github.com/isotopp/gonn/internal/storage"
	"github.com/isotopp/gonn/internal/walsync"
)

// A round that cannot sync the article store because the disk is full returns
// an error, so no reader post is confirmed by it, and the store is not failed:
// a later round syncs it. A sync that fails is for good.
func TestRoundOnAFullDiskIsNoFailure(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir := t.TempDir()
	var writing, syncing atomic.Bool
	fault := func(set *atomic.Bool, errno syscall.Errno) func(string) error {
		return func(string) error {
			if set.Load() {
				return errno
			}
			return nil
		}
	}
	history, err := articles.Open(ctx, filepath.Join(dir, articles.Dirname),
		articles.Options{Faults: articles.Faults{Write: fault(&writing, syscall.ENOSPC), Sync: fault(&syncing, syscall.EIO)}})
	if err != nil {
		t.Fatal(err)
	}
	defer closeArticleStore(history)
	controls, err := metadata.Open(ctx, filepath.Join(dir, metadata.Filename))
	if err != nil {
		t.Fatal(err)
	}
	defer controls.Close()
	buffers := storage.Fixed(storage.Configuration{}, map[string]*spool.Buffer{}, history)
	queues := outbound.New(outbound.Options{Site: dir, QueueRoot: dir})
	defer queues.Close()
	state := admissionstate.New(nil)
	var round siteRound
	runner := round.start(time.Hour, buffers, history, controls, queues, state, nil)
	defer round.stop()
	confirm := postSync(runner)
	file := func(id string) <-chan error {
		done := make(chan error, 1)
		go func() {
			done <- history.Remember(context.Background(), articles.History{MessageID: id, PostedAt: time.Now(), ArrivedAt: time.Now()})
		}()
		return done
	}
	if err := <-file("<filed@example.net>"); err != nil {
		t.Fatal(err)
	}

	writing.Store(true)
	held := file("<held@example.net>")
	for began := time.Now(); ; time.Sleep(time.Millisecond) {
		if storeState, _ := history.State(); storeState == articles.Full {
			break
		} else if time.Since(began) > 10*time.Second {
			t.Fatal("the write is not held")
		}
	}
	for range 2 {
		if err := confirm(ctx); !errors.Is(err, syscall.ENOSPC) {
			t.Fatalf("a post on a full disk is confirmed with %v; want an error", err)
		}
	}
	if snapshot := state.Snapshot(); snapshot.State != admissionstate.Running || len(snapshot.Failed) != 0 {
		t.Fatalf("admission after a round that waits for space: %+v; want running", snapshot)
	}
	writing.Store(false)
	if err := <-held; err != nil {
		t.Fatal(err)
	}
	if err := confirm(ctx); err != nil || history.Changed() {
		t.Fatalf("the round once there is space: %v, changed %v", err, history.Changed())
	}

	if err := <-file("<last@example.net>"); err != nil {
		t.Fatal(err)
	}
	syncing.Store(true)
	if err := confirm(ctx); !errors.Is(err, syscall.EIO) {
		t.Fatalf("a post after a failed sync is confirmed with %v; want an error", err)
	}
	if snapshot := state.Snapshot(); snapshot.State != admissionstate.Failed || snapshot.Reason != "article store failed" {
		t.Fatalf("admission after a failed sync: %+v; want failed", snapshot)
	}
}

// codedError is an error of SQLite.
type codedError int

func (e codedError) Error() string { return fmt.Sprintf("sqlite error (%d)", int(e)) }
func (e codedError) Code() int     { return int(e) }

// A checkpoint that finds no space is tried again: the log that it copies is
// already durable. Nothing else that fails in the round of a database is.
func TestWhatWaitsForSpaceInARound(t *testing.T) {
	t.Parallel()
	const full, ioError = codedError(13), codedError(10)
	for _, c := range []struct {
		err  error
		want bool
	}{
		{&walsync.CheckpointError{Err: full}, true},
		{&walsync.CheckpointError{Err: ioError}, false},
		{full, false},
		{fmt.Errorf("database sync failed: %w", syscall.ENOSPC), false},
	} {
		if got := checkpointWaits(c.err); got != c.want {
			t.Errorf("checkpointWaits(%v) = %v, want %v", c.err, got, c.want)
		}
	}
}
