package storage

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/spool"
)

// referencedStore says that every buffer has references.
type referencedStore struct {
	ArticleStore
	references int64
	counting   func() error // Is called before each count.
}

func (s *referencedStore) LastBufferReference(context.Context, [16]byte) (int64, error) {
	return s.references, nil
}

func (s *referencedStore) CountBufferReferences(context.Context, [16]byte) (int64, error) {
	return s.references, s.counting()
}

// openReferenced has the buffer second retired, with references.
func openReferenced(t *testing.T, references int64) (*testSite, *Manager, *referencedStore) {
	t.Helper()
	site, manager := newRingSite(t)
	retireSecond(t, manager)
	must(t, manager.Close())
	history := &referencedStore{ArticleStore: site.history, references: references}
	manager, err := Open(site.dir, site.storage, spool.Options{}, history)
	must(t, err)
	t.Cleanup(func() { _ = manager.Close() })
	history.counting = func() error { return nil }
	return site, manager, history
}

// To count the references of a large buffer takes long. The storage page, a plan and a
// reload do not wait for that, and what gonn does by itself does not count at all.
func TestRemovalsCountWithoutTheLock(t *testing.T) {
	_, manager, history := openReferenced(t, 120)
	counts := 0
	history.counting = func() error {
		counts++
		if !manager.mu.TryLock() {
			t.Error("the lock is held during a count")
			return nil
		}
		manager.mu.Unlock()
		return nil
	}
	if _, err := manager.RemoveBuffer(t.Context(), []string{"second"}); err == nil || err.Error() != `buffer "second" is not ready for removal: 120 article references remain` {
		t.Errorf("RemoveBuffer = %v", err)
	}
	if out, err := manager.CleanupBuffers(t.Context(), nil); err != nil || out != "kept buffer second: 120 article references remain\n" {
		t.Errorf("CleanupBuffers = %q, %v", out, err)
	}
	if out, err := manager.AutoRemoveBuffer(t.Context(), []string{"second"}); err != nil || out != "buffer second will be removed when empty (120 article references remain)\n" {
		t.Errorf("AutoRemoveBuffer = %q, %v", out, err)
	}
	if counts != 3 {
		t.Errorf("%d counts for three commands", counts)
	}
	if removed := manager.RemoveMarkedBuffers(t.Context()); len(removed) != 0 || counts != 3 {
		t.Errorf("RemoveMarkedBuffers removed %q, with %d counts", removed, counts-3)
	}
}

// The last reference goes between the look and the count.
func TestARemovalOfABufferThatEmptiesMeanwhile(t *testing.T) {
	_, manager, history := openReferenced(t, 1)
	history.counting = func() error { history.references = 0; return nil }
	if out, err := manager.RemoveBuffer(t.Context(), []string{"second"}); err != nil || out != "removed buffer second\n" {
		t.Errorf("RemoveBuffer = %q, %v", out, err)
	}
}

// Only a mark was to be saved, so the words do not speak of a deletion that failed.
func TestTheWordsForAMarkThatCannotBeSaved(t *testing.T) {
	site, manager, history := openReferenced(t, 5)
	end := site.noSync()
	must(t, os.Chmod(site.dir, 0o500))
	_, err := manager.AutoRemoveBuffer(t.Context(), []string{"second"})
	end()
	if fault, ok := errors.AsType[*Fault](err); !ok || !strings.HasPrefix(fault.Words, "gonn could not save that buffer second is to be deleted once it is empty") {
		t.Errorf("AutoRemoveBuffer = %#v", err)
	}
	history.counting = func() error { return errors.New("cannot count") }
	if out, err := manager.AutoRemoveBuffer(t.Context(), []string{"second"}); err != nil || out != "buffer second will be removed when empty (article references remain)\n" {
		t.Errorf("without a count: %q, %v", out, err)
	}
}
