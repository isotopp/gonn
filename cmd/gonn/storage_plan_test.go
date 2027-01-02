package main

import (
	"errors"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articles/articlestest"
	"github.com/isotopp/gonn/internal/spool"
	"github.com/isotopp/gonn/internal/storage"
)

// Without a word about free space, what is staged can still be looked at and dropped.
// What needs no space can be applied too.
func TestThePlanWithoutTheFreeSpace(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := spool.Create(filepath.Join(dir, "default.cycbuff"), 64<<10); err != nil {
		t.Fatal(err)
	}
	stored, err := storage.Open(dir, dir, spool.Options{}, articlestest.Open(t, dir, articles.Options{}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stored.Close() })
	s := &daemon{storage: stored, storageRoom: func() (int64, error) { return -1, syscall.EIO }}
	if _, err := stored.AddMetabuf([]string{"local"}); err != nil {
		t.Fatal(err)
	}
	if plan, err := s.planSync(nil); err != nil || plan.Refusal != "" || plan.FreeBytes != nil {
		t.Errorf("a metabuf: %+v, %v", plan, err)
	}
	if _, err := stored.AddBuffer([]string{"local", "64KiB"}); err != nil {
		t.Fatal(err)
	}
	plan, err := s.planSync(nil)
	if err != nil || plan.Shown == "" || !strings.Contains(plan.Refusal, "cannot read how much space is free") || plan.FreeBytes != nil || len(plan.Makes) != 1 {
		t.Fatalf("a buffer: %+v, %v", plan, err)
	}
	if _, err := s.syncStorage(t.Context(), []string{plan.Shown}); !errors.Is(err, syscall.EIO) || !strings.Contains(wordsForWeb("storage.sync", err), "stay staged (the disk failed") {
		t.Errorf("sync = %v", err)
	}
	if _, err := stored.Discard(plan.Shown); err != nil {
		t.Errorf("discard = %v", err)
	}
}
