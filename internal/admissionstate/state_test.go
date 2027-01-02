package admissionstate_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/isotopp/gonn/internal/admissionstate"
)

// logBuffer collects a tracker's log lines.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *logBuffer) lines() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Split(strings.TrimSuffix(l.buf.String(), "\n"), "\n")
}

func (l *logBuffer) count(text string) int {
	n := 0
	for _, line := range l.lines() {
		if strings.Contains(line, text) {
			n++
		}
	}
	return n
}

func newTracker(t *testing.T) (*admissionstate.Tracker, *logBuffer) {
	t.Helper()
	var log logBuffer
	logger := slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		},
	}))
	return admissionstate.New(logger), &log
}

// articleStore stands for the article store that a tracker follows.
type articleStore struct {
	mu  sync.Mutex
	err error
}

// set sets why the store takes no articles.
func (s *articleStore) set(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.err = err
}

func (s *articleStore) why() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

func newFollower(t *testing.T) (*articleStore, *admissionstate.Tracker, *logBuffer) {
	t.Helper()
	store := &articleStore{}
	tracker, log := newTracker(t)
	tracker.FollowArticles(store.why)
	return store, tracker, log
}

func expectState(t *testing.T, tracker *admissionstate.Tracker, want admissionstate.State) {
	t.Helper()
	if got := tracker.State(); got != want {
		t.Fatalf("state %s, want %s", got, want)
	}
	if got := tracker.Snapshot().State; got != want {
		t.Fatalf("snapshot state %s, want %s", got, want)
	}
}

func TestStateNames(t *testing.T) {
	var names []string
	for _, state := range admissionstate.States {
		names = append(names, state.String())
	}
	if got := strings.Join(names, " "); got != "running disk_full low_space failed" {
		t.Fatalf("states %q", got)
	}
}

func TestNewTrackerIsRunning(t *testing.T) {
	_, tracker, log := newFollower(t)
	expectState(t, tracker, admissionstate.Running)
	if !tracker.Admits() || !tracker.WritesStores() {
		t.Fatal("a running site does not admit articles or write metadata")
	}
	snapshot := tracker.Snapshot()
	if snapshot.Reason != "" || len(snapshot.Failed) != 0 {
		t.Fatalf("running snapshot %+v", snapshot)
	}
	tracker.Update()
	if n := log.count("admission"); n != 0 {
		t.Fatalf("a running store logged:\n%s", strings.Join(log.lines(), "\n"))
	}
}

// The state follows the article store, also when nobody files.
func TestAFullArticleStoreSetsDiskFullUntilItHasSpace(t *testing.T) {
	store, tracker, log := newFollower(t)
	full := fmt.Errorf("article store: %w", syscall.ENOSPC)
	store.set(full)
	if tracker.Admits() {
		t.Fatal("disk_full admits articles")
	}
	expectState(t, tracker, admissionstate.DiskFull)
	if !tracker.WritesStores() {
		t.Fatal("disk_full stops metadata writes")
	}
	if snapshot := tracker.Snapshot(); snapshot.Reason != "out of space: article store: no space left on device" || len(snapshot.Failed) != 0 {
		t.Fatalf("disk_full snapshot %+v", snapshot)
	}
	if lines := log.lines(); len(lines) != 1 || !strings.Contains(lines[0], "level=WARN msg=\"admission state changed\" state=disk_full") {
		t.Fatalf("want one warning for disk_full, got:\n%s", strings.Join(lines, "\n"))
	}

	store.set(nil)
	tracker.Update()
	if lines := log.lines(); len(lines) != 2 || !strings.Contains(lines[1], "level=INFO msg=\"admission state changed\" state=running") ||
		!strings.Contains(lines[1], "has space again") {
		t.Fatalf("want one line for the return to running, got:\n%s", strings.Join(lines, "\n"))
	}
	expectState(t, tracker, admissionstate.Running)
	if snapshot := tracker.Snapshot(); snapshot.Reason != "" || !tracker.Admits() {
		t.Fatalf("running again with reason %q", snapshot.Reason)
	}

	store.set(full)
	expectState(t, tracker, admissionstate.DiskFull)
	if n := log.count("state=disk_full"); n != 2 {
		t.Fatalf("a second full disk was not logged once:\n%s", strings.Join(log.lines(), "\n"))
	}
}

// Too many open files stop admission like a full disk, but the operator must not
// look for space.
func TestTooManyOpenFilesAreNamed(t *testing.T) {
	store, tracker, log := newFollower(t)
	store.set(fmt.Errorf("article store: %w", syscall.ENFILE))
	expectState(t, tracker, admissionstate.DiskFull)
	if reason := tracker.Snapshot().Reason; reason != "article store: too many open files in system" {
		t.Errorf("reason %q", reason)
	}
	store.set(fmt.Errorf("article store: %w", syscall.ENOSPC))
	if reason := tracker.Snapshot().Reason; reason != "out of space: article store: no space left on device" {
		t.Errorf("reason %q once the disk is full", reason)
	}
	store.set(fmt.Errorf("article store: %w", syscall.EMFILE))
	if reason := tracker.Snapshot().Reason; reason != "article store: too many open files" {
		t.Errorf("reason %q", reason)
	}
	store.set(nil)
	expectState(t, tracker, admissionstate.Running)
	if lines := log.lines(); len(lines) != 2 || strings.Contains(lines[0], "space") || !strings.Contains(lines[1], "can open files again") {
		t.Errorf("log:\n%s", strings.Join(lines, "\n"))
	}
}

func TestAFailedArticleStoreFailsUntilRestart(t *testing.T) {
	store, tracker, log := newFollower(t)
	store.set(syscall.ENOSPC)
	expectState(t, tracker, admissionstate.DiskFull)
	// What the store calls a failure is one whatever its errno.
	store.set(failure{fmt.Errorf("sync: %w", syscall.ENOSPC)})
	if tracker.Admits() || tracker.WritesStores() {
		t.Fatal("a failed site admits articles or writes metadata")
	}
	expectState(t, tracker, admissionstate.Failed)

	// Nothing but a restart ends it.
	store.set(syscall.ENOSPC)
	expectState(t, tracker, admissionstate.Failed)
	store.set(nil)
	tracker.StoreFailed("articles", errors.New("later failure"))
	tracker.SetLowSpace("storage has 5 MiB free", 0, 0)
	tracker.ClearLowSpace("space again")
	expectState(t, tracker, admissionstate.Failed)

	snapshot := tracker.Snapshot()
	if len(snapshot.Failed) != 1 || snapshot.Failed[0].Store != "articles" || snapshot.Failed[0].Err.Error() != "sync: no space left on device" {
		t.Fatalf("failed snapshot %+v; want the article store with its first error", snapshot)
	}
	if snapshot.Reason != "article store failed" {
		t.Fatalf("reason %q", snapshot.Reason)
	}
	lines := log.lines()
	if len(lines) != 2 || !strings.Contains(lines[1], `level=ERROR msg="admission state changed" state=failed`) ||
		!strings.Contains(lines[1], "store=articles") || !strings.Contains(lines[1], "no space left on device") {
		t.Fatalf("want disk_full, then one error for failed, got:\n%s", strings.Join(lines, "\n"))
	}
}

// A store that fails after the other is listed too.
func TestBothStoresFail(t *testing.T) {
	store, tracker, log := newFollower(t)
	tracker.StoreFailed("metadata", syscall.EIO)
	store.set(failure{errDamaged})
	if snapshot := tracker.Snapshot(); snapshot.Reason != "metadata database failed" || len(snapshot.Failed) != 2 || !errors.Is(snapshot.Failed[0].Err, errDamaged) {
		t.Errorf("snapshot %+v; want both stores, and the first as the reason", snapshot)
	}
	if n := log.count("state=failed"); n != 1 {
		t.Errorf("want one line for failed, got:\n%s", strings.Join(log.lines(), "\n"))
	}
}

func TestAFailedSyncOfTheArticlesOrTheMetadataFails(t *testing.T) {
	for store, reason := range map[string]string{"articles": "article store failed", "metadata": "metadata database failed"} {
		tracker, log := newTracker(t)
		// A failed sync is permanent whatever its errno: the kernel may have
		// dropped what it could not write.
		tracker.StoreFailed(store, syscall.ENOSPC)
		expectState(t, tracker, admissionstate.Failed)
		// The first failure is the reason, and both are listed.
		tracker.StoreFailed("articles", syscall.EIO)
		tracker.StoreFailed("metadata", syscall.EIO)
		if snapshot := tracker.Snapshot(); snapshot.Reason != reason || len(snapshot.Failed) != 2 {
			t.Errorf("%s: snapshot %+v; want %q and both stores", store, snapshot, reason)
		}
		if n := log.count("state=failed"); n != 1 {
			t.Errorf("%s: want one line for failed, got:\n%s", store, strings.Join(log.lines(), "\n"))
		}
	}
}

// The control messages write the metadata database, and no article waits for
// them: only a permanent failure counts.
func TestControlWrite(t *testing.T) {
	tracker, _ := newTracker(t)
	for _, err := range []error{nil, codeError{13}, syscall.ENOSPC, errors.New("no such table"), context.Canceled} {
		tracker.ControlWrite(err)
		expectState(t, tracker, admissionstate.Running)
	}
	tracker.ControlWrite(fmt.Errorf("hold control message: %w", codeError{778}))
	expectState(t, tracker, admissionstate.Failed)
	if snapshot := tracker.Snapshot(); snapshot.Reason != "metadata database failed" || snapshot.Failed[0].Store != "metadata" {
		t.Fatalf("snapshot %+v", snapshot)
	}
}

func TestOtherFailedStoresLeaveTheStateAlone(t *testing.T) {
	tracker, log := newTracker(t)
	first := errors.New("buffer sync failed: input/output error")
	tracker.StoreFailed("queue:down", errors.New("sync peer queue: input/output error"))
	tracker.StoreFailed("cycbuff:default", first)
	tracker.StoreFailed("cycbuff:default", errors.New("second"))
	expectState(t, tracker, admissionstate.Running)
	if !tracker.Admits() {
		t.Fatal("a failed cycbuff or queue stopped admission")
	}
	snapshot := tracker.Snapshot()
	if len(snapshot.Failed) != 2 || snapshot.Failed[0].Store != "cycbuff:default" || snapshot.Failed[0].Err != first ||
		snapshot.Failed[1].Store != "queue:down" {
		t.Fatalf("failed stores %+v; want both, by name, with the first error", snapshot.Failed)
	}
	// Whoever reports such a failure logs it; the state did not change.
	if n := log.count("admission"); n != 0 {
		t.Fatalf("a failed cycbuff or queue logged a state change:\n%s", strings.Join(log.lines(), "\n"))
	}

	tracker.StoreFailed("metadata", syscall.EIO)
	if snapshot := tracker.Snapshot(); len(snapshot.Failed) != 3 || snapshot.State != admissionstate.Failed {
		t.Fatalf("snapshot %+v", snapshot)
	}
}

func TestLowSpace(t *testing.T) {
	tracker, log := newTracker(t)
	tracker.SetLowSpace("storage has 5 MiB free", 0, 0)
	expectState(t, tracker, admissionstate.LowSpace)
	if tracker.Admits() || !tracker.WritesStores() {
		t.Fatal("low_space admits articles or stops expiry")
	}
	// A later round may report other figures; the state stays.
	tracker.SetLowSpace("storage has 4 MiB free", 4, 9)
	if got := tracker.Snapshot(); got.Reason != "storage has 4 MiB free" || got.Free != 4 || got.Enough != 9 {
		t.Fatalf("snapshot %+v", got)
	}

	tracker.ClearLowSpace("storage has 2 GiB free")
	tracker.ClearLowSpace("storage has 3 GiB free")
	expectState(t, tracker, admissionstate.Running)
	if got := tracker.Snapshot(); got.Reason != "" || got.Free != 0 || got.Enough != 0 {
		t.Fatalf("snapshot %+v while running", got)
	}
	lines := log.lines()
	if len(lines) != 2 || !strings.Contains(lines[0], "state=low_space") || !strings.Contains(lines[0], "storage has 5 MiB free") ||
		!strings.Contains(lines[1], "state=running") || !strings.Contains(lines[1], "storage has 2 GiB free") {
		t.Fatalf("want low_space and running once each with their reasons, got:\n%s", strings.Join(lines, "\n"))
	}
}

// While the article store is full, disk_full hides low_space.
func TestAFullDiskThatIsAlsoLow(t *testing.T) {
	store, tracker, log := newFollower(t)
	expect := func(state admissionstate.State, reason string, logged int) {
		t.Helper()
		expectState(t, tracker, state)
		if got := tracker.Snapshot().Reason; !strings.Contains(got, reason) {
			t.Errorf("%s with reason %q, want %q", state, got, reason)
		}
		if lines := log.lines(); len(lines) != logged || !strings.Contains(lines[logged-1], "state="+state.String()) {
			t.Errorf("want %d lines, the last for %s, got:\n%s", logged, state, strings.Join(lines, "\n"))
		}
	}
	tracker.SetLowSpace("500 MiB free", 0, 0)
	expect(admissionstate.LowSpace, "500 MiB free", 1)
	store.set(syscall.ENOSPC)
	expect(admissionstate.DiskFull, "out of space", 2)
	tracker.SetLowSpace("5 MiB free", 0, 0)
	expect(admissionstate.DiskFull, "out of space", 2)
	store.set(nil)
	expect(admissionstate.LowSpace, "5 MiB free", 3)
	tracker.ClearLowSpace("2 GiB free")
	expect(admissionstate.Running, "", 4)

	// A disk that fills up between two rounds is full and not low first, and
	// back to normal at once.
	store.set(syscall.ENOSPC)
	tracker.SetLowSpace("5 MiB free", 0, 0)
	expect(admissionstate.DiskFull, "out of space", 5)
	store.set(nil)
	tracker.ClearLowSpace("2 GiB free")
	expect(admissionstate.Running, "", 6)
}

func TestConcurrentReadingsLogEachChangeOnce(t *testing.T) {
	store, tracker, log := newFollower(t)
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			for j := range 200 {
				if (i+j)%3 == 0 {
					store.set(syscall.ENOSPC)
				} else {
					store.set(nil)
				}
				_ = tracker.State()
				_ = tracker.Snapshot()
			}
		})
	}
	wg.Wait()
	store.set(nil)
	expectState(t, tracker, admissionstate.Running)
	if full, running := log.count("state=disk_full"), log.count("state=running"); full != running {
		t.Fatalf("%d changes to disk_full and %d back to running; each change must be logged once", full, running)
	}
}
