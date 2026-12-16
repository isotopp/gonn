package admissionstate_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"strings"
	"sync"
	"syscall"
	"testing"

	"gonn/internal/admissionstate"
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
	tracker, log := newTracker(t)
	expectState(t, tracker, admissionstate.Running)
	if !tracker.Admits() || !tracker.WritesMetadata() {
		t.Fatal("a running site does not admit articles or write metadata")
	}
	snapshot := tracker.Snapshot()
	if snapshot.Reason != "" || len(snapshot.Failed) != 0 {
		t.Fatalf("running snapshot %+v", snapshot)
	}
	tracker.ArticleWrite(nil)
	if n := log.count("admission"); n != 0 {
		t.Fatalf("a successful commit logged:\n%s", strings.Join(log.lines(), "\n"))
	}
}

func TestATemporaryArticleFailureSetsDiskFullUntilACommitSucceeds(t *testing.T) {
	tracker, log := newTracker(t)
	for range 3 {
		tracker.ArticleWrite(syscall.ENOSPC)
	}
	expectState(t, tracker, admissionstate.DiskFull)
	// Each article still tries its own commit, so that the first one that
	// finds space again ends the state.
	if !tracker.Admits() || !tracker.WritesMetadata() {
		t.Fatal("disk_full stops admission or metadata writes")
	}
	if snapshot := tracker.Snapshot(); !strings.Contains(snapshot.Reason, "no space left on device") || len(snapshot.Failed) != 0 {
		t.Fatalf("disk_full snapshot %+v", snapshot)
	}
	if lines := log.lines(); len(lines) != 1 || !strings.Contains(lines[0], "level=WARN msg=\"admission state changed\" state=disk_full") {
		t.Fatalf("want one warning for disk_full, got:\n%s", strings.Join(lines, "\n"))
	}

	// A failure that does not concern space changes nothing.
	tracker.ArticleWrite(errors.New("UNIQUE constraint failed"))
	expectState(t, tracker, admissionstate.DiskFull)

	tracker.ArticleWrite(nil)
	tracker.ArticleWrite(nil)
	expectState(t, tracker, admissionstate.Running)
	if snapshot := tracker.Snapshot(); snapshot.Reason != "" {
		t.Fatalf("running again with reason %q", snapshot.Reason)
	}
	if lines := log.lines(); len(lines) != 2 || !strings.Contains(lines[1], "level=INFO msg=\"admission state changed\" state=running") {
		t.Fatalf("want one line for the return to running, got:\n%s", strings.Join(lines, "\n"))
	}

	tracker.ArticleWrite(syscall.EDQUOT)
	expectState(t, tracker, admissionstate.DiskFull)
	if n := log.count("state=disk_full"); n != 2 {
		t.Fatalf("a second run of failures was not logged once:\n%s", strings.Join(log.lines(), "\n"))
	}
}

func TestAPermanentArticleFailureFailsUntilRestart(t *testing.T) {
	tracker, log := newTracker(t)
	tracker.ArticleWrite(syscall.ENOSPC)
	tracker.ArticleWrite(syscall.EIO)
	expectState(t, tracker, admissionstate.Failed)
	if tracker.Admits() || tracker.WritesMetadata() {
		t.Fatal("a failed site admits articles or writes metadata")
	}

	// Nothing but a restart ends it.
	tracker.ArticleWrite(nil)
	tracker.ArticleWrite(syscall.ENOSPC)
	tracker.ArticleWrite(syscall.EROFS)
	tracker.StoreFailed("articles", errors.New("later failure"))
	tracker.SetLowSpace("storage has 5 MiB free")
	tracker.ClearLowSpace("space again")
	expectState(t, tracker, admissionstate.Failed)

	snapshot := tracker.Snapshot()
	if len(snapshot.Failed) != 1 || snapshot.Failed[0].Store != "articles" || !errors.Is(snapshot.Failed[0].Err, syscall.EIO) {
		t.Fatalf("failed snapshot %+v; want the article store with its first error", snapshot)
	}
	if snapshot.Reason != "article store failed" {
		t.Fatalf("reason %q", snapshot.Reason)
	}
	lines := log.lines()
	if len(lines) != 2 || !strings.Contains(lines[1], `level=ERROR msg="admission state changed" state=failed`) ||
		!strings.Contains(lines[1], "store=articles") || !strings.Contains(lines[1], "input/output error") {
		t.Fatalf("want disk_full, then one error for failed, got:\n%s", strings.Join(lines, "\n"))
	}
}

// Expiry writes the article store outside filing, and its errors also hold the
// cycbuffs' read errors, which are no failure of the store.
func TestAPermanentExpiryWriteFails(t *testing.T) {
	cycbuffRead := fmt.Errorf("expire buffer default: %w", &fs.PathError{Op: "read", Path: "default.cycbuff", Err: syscall.EIO})
	for _, c := range []struct {
		name string
		err  error
		// failed is the error the failed article store keeps, or nil
		// if the state stays running.
		failed error
	}{
		{"nil", nil, nil},
		{"SQLITE_FULL", fmt.Errorf("prune article history: %w", codeError{13}), nil},
		{"injected ENOSPC", injectedError{13, syscall.ENOSPC}, nil},
		{"cycbuff read EIO", errors.Join(cycbuffRead), nil},
		{"context ended", context.Canceled, nil},
		{"SQLITE_IOERR_WRITE", fmt.Errorf("prune post ownership: %w", codeError{778}), codeError{778}},
		{"injected EIO", injectedError{778, syscall.EIO}, injectedError{778, syscall.EIO}},
		{"injected EROFS", injectedError{778, syscall.EROFS}, injectedError{778, syscall.EROFS}},
		{"failure with ENOSPC", fmt.Errorf("prune article history: %w", failure{syscall.ENOSPC}), failure{syscall.ENOSPC}},
		{"damage", failure{errDamaged}, errDamaged},
		{"joined with a cycbuff read", errors.Join(cycbuffRead, fmt.Errorf("expire buffer other: %w", codeError{778})), codeError{778}},
	} {
		t.Run(c.name, func(t *testing.T) {
			tracker, log := newTracker(t)
			tracker.ExpiryWrite(c.err)
			snapshot := tracker.Snapshot()
			if c.failed == nil {
				if snapshot.State != admissionstate.Running || len(snapshot.Failed) != 0 || log.count("admission") != 0 {
					t.Fatalf("ExpiryWrite(%v): %+v; want running without failed stores", c.err, snapshot)
				}
				return
			}
			if snapshot.State != admissionstate.Failed || len(snapshot.Failed) != 1 || snapshot.Failed[0].Store != admissionstate.ArticlesStore ||
				!errors.Is(snapshot.Failed[0].Err, c.failed) || strings.Contains(snapshot.Failed[0].Err.Error(), "default.cycbuff") {
				t.Fatalf("ExpiryWrite(%v): %+v; want failed articles with %v", c.err, snapshot, c.failed)
			}
			if n := log.count("state=failed"); n != 1 {
				t.Fatalf("want one line for failed, got:\n%s", strings.Join(log.lines(), "\n"))
			}
		})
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
	tracker.StoreFailed("queue:down", errors.New("database sync failed"))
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
	tracker.ArticleWrite(syscall.ENOSPC)
	tracker.SetLowSpace("storage has 5 MiB free")
	expectState(t, tracker, admissionstate.LowSpace)
	if tracker.Admits() || !tracker.WritesMetadata() {
		t.Fatal("low_space admits articles or stops expiry")
	}
	// A later round may report other figures; the state stays.
	tracker.SetLowSpace("storage has 4 MiB free")
	if got := tracker.Snapshot().Reason; got != "storage has 4 MiB free" {
		t.Fatalf("reason %q", got)
	}
	// A commit's outcome does not end the pause.
	tracker.ArticleWrite(nil)
	tracker.ArticleWrite(syscall.ENOSPC)
	expectState(t, tracker, admissionstate.LowSpace)

	tracker.ClearLowSpace("storage has 2 GiB free")
	tracker.ClearLowSpace("storage has 3 GiB free")
	expectState(t, tracker, admissionstate.Running)
	if got := tracker.Snapshot().Reason; got != "" {
		t.Fatalf("reason %q while running", got)
	}
	lines := log.lines()
	if len(lines) != 3 || !strings.Contains(lines[1], "state=low_space") || !strings.Contains(lines[1], "storage has 5 MiB free") ||
		!strings.Contains(lines[2], "state=running") || !strings.Contains(lines[2], "storage has 2 GiB free") {
		t.Fatalf("want disk_full, low_space and running once each, the last two with their reasons, got:\n%s", strings.Join(lines, "\n"))
	}
}

func TestConcurrentCommitsLogEachChangeOnce(t *testing.T) {
	tracker, log := newTracker(t)
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			for j := range 200 {
				if (i+j)%3 == 0 {
					tracker.ArticleWrite(syscall.ENOSPC)
				} else {
					tracker.ArticleWrite(nil)
				}
				_ = tracker.State()
				_ = tracker.Snapshot()
			}
		})
	}
	wg.Wait()
	full, running := log.count("state=disk_full"), log.count("state=running")
	if full != running && full != running+1 {
		t.Fatalf("%d changes to disk_full and %d back to running; each change must be logged once", full, running)
	}
	want := admissionstate.Running
	if full > running {
		want = admissionstate.DiskFull
	}
	expectState(t, tracker, want)
}
