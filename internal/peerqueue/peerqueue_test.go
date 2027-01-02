package peerqueue_test

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/peerqueue"
	"github.com/isotopp/gonn/internal/spool"
)

var start = time.Date(2026, 12, 17, 10, 0, 0, 123456789, time.UTC)

// entry returns the entry for the article <name@test>, queued at a time after
// start.
func entry(name string, after time.Duration) peerqueue.Entry {
	return peerqueue.Entry{
		QueuedAt:  start.Add(after),
		Token:     spool.Token{BufferID: [16]byte{0xab, 15: 1}, Position: 1 << 40, Length: int64(len(name))},
		MessageID: "<" + name + "@test>",
	}
}

// noSync keeps the tests from waiting for the disk.
func noSync(*os.File) error { return nil }

func open(t testing.TB, dir string, options peerqueue.Options) *peerqueue.Queue {
	t.Helper()
	if options.FileSync == nil {
		options.FileSync = noSync
	}
	q, err := peerqueue.Open(dir, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = q.Close() })
	return q
}

// add appends articles that arrive at the same time.
func add(t testing.TB, q *peerqueue.Queue, after time.Duration, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := q.Append(entry(name, after)); err != nil {
			t.Fatal(err)
		}
	}
}

func take(t testing.TB, q *peerqueue.Queue, limit int) []peerqueue.Entry {
	t.Helper()
	entries, err := q.Take(start, time.Time{}, limit)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func read(t testing.TB, dir string) []peerqueue.Entry {
	t.Helper()
	entries, err := peerqueue.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

// want compares the names of the entries with a list separated by spaces.
func want(t testing.TB, what string, entries []peerqueue.Entry, names string) {
	t.Helper()
	var got []string
	for _, e := range entries {
		got = append(got, strings.TrimSuffix(strings.TrimPrefix(e.MessageID, "<"), "@test>"))
	}
	if strings.Join(got, " ") != names {
		t.Fatalf("%s: got %q, want %q", what, strings.Join(got, " "), names)
	}
}

// files returns the contents of the files in dir by name.
func files(t testing.TB, dir string) map[string]string {
	t.Helper()
	contents := map[string]string{}
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		contents[e.Name()] = string(data)
	}
	return contents
}

// newest returns the path of the newest segment.
func newest(t testing.TB, dir string) string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*.segment"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("the queue has no segment: %v", err)
	}
	return paths[len(paths)-1]
}

func TestEntriesComeBackInOrder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "peer")
	q := open(t, dir, peerqueue.Options{})
	add(t, q, 0, "a1", "a2", "a3")
	add(t, q, time.Hour, "b1", "b2")
	add(t, q, 2*time.Hour, "c1", "c2")
	if n := len(files(t, dir)); n != 3 {
		t.Fatalf("%d segments; want one for each hour", n)
	}
	want(t, "Read", read(t, dir), "c1 c2 b1 b2 a1 a2 a3")

	for range 2 { // The second time, what was taken before the close comes back.
		want(t, "one segment", take(t, q, 1), "c1")
		want(t, "across segments", take(t, q, 4), "c2 b1 b2 a1")
		if err := q.Close(); err != nil {
			t.Fatal(err)
		}
		q = open(t, dir, peerqueue.Options{})
	}

	want(t, "backlog", take(t, q, 3), "c1 c2 b1")
	add(t, q, 2*time.Hour+time.Minute, "c3")
	want(t, "new in the same segment", take(t, q, 2), "c3 b2")
	add(t, q, 3*time.Hour, "d1")
	last := take(t, q, 10)
	want(t, "new in a new segment", last, "d1 a1 a2 a3")
	want(t, "empty", take(t, q, 10), "")

	got, expected := last[0], entry("d1", 3*time.Hour)
	if got.QueuedAt != expected.QueuedAt || got.Token != expected.Token || got.MessageID != expected.MessageID {
		t.Fatalf("got %+v, want %+v", got, expected)
	}
}

func TestSegmentSize(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "peer")
	q := open(t, dir, peerqueue.Options{SegmentSize: 150}) // Two lines.
	add(t, q, 0, "a1", "a2", "b1", "b2", "c1")
	if n := len(files(t, dir)); n != 3 {
		t.Fatalf("%d segments; want 3", n)
	}
	entries := take(t, q, 10)
	want(t, "Take", entries, "c1 b1 b2 a1 a2")
	// Sequences grow from segment to segment, also when the clock stands still.
	if entries[4].Sequence >= entries[1].Sequence || entries[2].Sequence >= entries[0].Sequence {
		t.Errorf("sequences are not in the order of arrival: %+v", entries)
	}
}

func TestReleasedEntriesAreNextInLine(t *testing.T) {
	q := open(t, filepath.Join(t.TempDir(), "peer"), peerqueue.Options{})
	add(t, q, 0, "a1", "a2")
	add(t, q, time.Hour, "b1", "b2", "b3", "b4")
	taken := take(t, q, 5)
	want(t, "taken", taken, "b1 b2 b3 b4 a1")
	q.Release(taken[4:])
	q.Release(taken[2:3])
	q.Release(taken[:1])
	want(t, "released", take(t, q, 2), "b1 b3")
	want(t, "released, and no more than asked for", take(t, q, 1), "a1")
	want(t, "the rest", take(t, q, 10), "a2")
}

func TestOpenMakesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "peer")
	q := open(t, dir, peerqueue.Options{})
	want(t, "Take", take(t, q, 1), "")
	want(t, "Read", read(t, dir), "")
	if q.Changed() {
		t.Error("a queue without files reports a change")
	}
	if err := q.Sync(); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the directory is there before the first append: %v", err)
	}

	add(t, q, 0, "a1")
	for path, mode := range map[string]fs.FileMode{dir: fs.ModeDir | 0700, newest(t, dir): 0600} {
		if info, err := os.Stat(path); err != nil || info.Mode() != mode {
			t.Errorf("%s: mode %v, error %v; want %v", path, info.Mode(), err, mode)
		}
	}
}

// A late append must not bring back a queue that was closed and deleted.
func TestAppendAfterClose(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "peer")
	q := open(t, dir, peerqueue.Options{})
	if err := q.Close(); err != nil {
		t.Fatal(err)
	}
	if err := q.Append(entry("a1", 0)); !errors.Is(err, fs.ErrClosed) {
		t.Errorf("Append after Close = %v; want ErrClosed", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Append after Close made the directory: %v", err)
	}
}

// A crash can leave the last segment cut off anywhere, or with zeros at its
// end.
func TestDamagedEnd(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "peer")
	q := open(t, dir, peerqueue.Options{})
	add(t, q, 0, "a1", "a2", "a3")
	if err := q.Close(); err != nil {
		t.Fatal(err)
	}
	path := newest(t, dir)
	whole := files(t, dir)[filepath.Base(path)]
	line := strings.Index(whole, "\n") + 1
	names := []string{"", "a1", "a1 a2", "a1 a2 a3"}

	check := func(what, data, lines string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		want(t, what+", Read", read(t, dir), lines)
		if now, err := os.ReadFile(path); err != nil || string(now) != data {
			t.Fatalf("%s: Read changed the file, or %v", what, err)
		}
		q := open(t, dir, peerqueue.Options{})
		add(t, q, time.Minute, "new")
		want(t, what+", Take", take(t, q, 10), strings.TrimSpace(lines+" new"))
		if err := q.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for cut := line; cut <= len(whole); cut++ {
		lines := names[strings.Count(whole[:cut], "\n")]
		check(fmt.Sprintf("cut off at byte %d", cut), whole[:cut], lines)
		// Zeros take the same way, so a few places will do.
		if cut%line < 2 || cut%line == line-1 {
			check(fmt.Sprintf("zeros from byte %d", cut), whole[:cut]+strings.Repeat("\x00", len(whole)-cut), lines)
		}
	}
}

// captureLog returns what is logged until the test ends.
func captureLog(t *testing.T) *bytes.Buffer {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	return &log
}

func TestDamagedLinesAreSkipped(t *testing.T) {
	log := captureLog(t)

	dir := filepath.Join(t.TempDir(), "peer")
	q := open(t, dir, peerqueue.Options{})
	add(t, q, 0, "a1", "a2", "a3", "a4", "a5", "a6", "a7", "a8")
	if err := q.Close(); err != nil {
		t.Fatal(err)
	}
	path := newest(t, dir)
	lines := strings.SplitAfter(files(t, dir)[filepath.Base(path)], "\n")
	lines[1] = strings.Repeat("\x00", 100<<10) + lines[1] // a2
	lines[2] = "\n"
	lines[3] = strings.Replace(lines[3], "2026-", "2026+", 1)
	lines[4] = strings.Replace(lines[4], " ab", " xb", 1)
	lines[5] = strings.Replace(lines[5], "@test>", "", 1)
	lines[6] = strings.Replace(lines[6], " ab", " ", 1)
	if err := os.WriteFile(path, []byte(strings.Join(lines, "")), 0600); err != nil {
		t.Fatal(err)
	}
	q = open(t, dir, peerqueue.Options{})
	want(t, "first", take(t, q, 1), "a1")
	want(t, "after the damage", take(t, q, 1), "a8")
	if n := strings.Count(log.String(), path); n != 1 {
		t.Errorf("the file is logged %d times; want once:\n%s", n, log.String())
	}
}

// breakSegment puts a directory in the place of a segment, which can be opened and
// not read. The caller gets a function that puts the file back.
func breakSegment(t *testing.T, path string) (repair func()) {
	t.Helper()
	whole := filepath.Join(t.TempDir(), "whole")
	if err := errors.Join(os.Rename(path, whole), os.Mkdir(path, 0700)); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := errors.Join(os.Remove(path), os.Rename(whole, path)); err != nil {
			t.Fatal(err)
		}
	}
}

// A segment that cannot be read does not hold up the rest, neither while gonn
// runs nor at a start. It is kept until it is purged or too old, and if it can be
// read again after a restart, its articles go out.
func TestUnreadableSegment(t *testing.T) {
	none := func(spool.Token) bool { return false }
	for _, last := range []bool{false, true} {
		for _, reopen := range []bool{false, true} {
			t.Run(fmt.Sprintf("the last segment %v, at a start %v", last, reopen), func(t *testing.T) {
				log := captureLog(t)
				dir := filepath.Join(t.TempDir(), "peer")
				q := open(t, dir, peerqueue.Options{})
				add(t, q, 0, "a1")
				add(t, q, time.Hour, "b1", "b2", "b3")
				taken := take(t, q, 2)
				q.Settle(taken[:1])
				path, rest := newest(t, dir), "a1"
				if !last {
					add(t, q, 2*time.Hour, "c1")
					rest = "c1 a1"
				}
				again := func() {
					if reopen {
						if err := q.Close(); err != nil {
							t.Fatal(err)
						}
						q = open(t, dir, peerqueue.Options{})
					}
				}
				repair := breakSegment(t, path)
				again()
				want(t, "the others", take(t, q, 10), rest)
				want(t, "nothing is left", take(t, q, 10), "")
				add(t, q, time.Hour+time.Minute, "d1")
				want(t, "a new one", take(t, q, 10), "d1")
				if _, err := q.Expire(start.Add(time.Hour), none); err != nil {
					t.Fatal(err)
				}
				if n := strings.Count(log.String(), "level=ERROR"); n != 1 || !strings.Contains(log.String(), path) {
					t.Errorf("%d errors are logged; want one that names the file:\n%s", n, log)
				}

				repair()
				if err := q.Close(); err != nil {
					t.Fatal(err)
				}
				q = open(t, dir, peerqueue.Options{})
				left := []string{}
				for _, e := range take(t, q, 10) {
					if strings.HasPrefix(e.MessageID, "<b") {
						left = append(left, e.MessageID)
					}
				}
				if !slices.Equal(left, []string{"<b2@test>", "<b3@test>"}) {
					t.Errorf("after a restart %q are there of the segment; want b2 and b3", left)
				}

				if err := q.Close(); err != nil {
					t.Fatal(err)
				}
				breakSegment(t, path)
				q = open(t, dir, peerqueue.Options{})
				if n, err := q.Expire(start.Add(2*time.Hour-time.Second), none); err != nil {
					t.Fatalf("Expire = %d, %v", n, err)
				}
				if _, err := os.Stat(path); err != nil {
					t.Errorf("Expire deletes a segment that can have newer articles: %v", err)
				}
				if reopen {
					if _, err := q.Expire(start.Add(2*time.Hour), none); err != nil {
						t.Fatal(err)
					}
				} else if _, err := q.Purge(nil); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("the segment is still there: %v", err)
				}
			})
		}
	}
}

// After the clock went back, new articles do not go behind the backlog.
func TestNewSegmentAfterTheClockWentBack(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "peer")
	q := open(t, dir, peerqueue.Options{})
	add(t, q, 10*time.Hour, "a1", "a2")
	add(t, q, 9*time.Hour+time.Second, "a3") // Less than an hour.
	for range 2 {
		add(t, q, 0, "b1")
		add(t, q, time.Minute, "b2")
		want(t, "the new ones", take(t, q, 2), "b1 b2")
		if n := len(files(t, dir)); n != 2 {
			t.Fatalf("%d segments; want 2", n)
		}
		if _, err := q.Purge(nil); err != nil {
			t.Fatal(err)
		}
		add(t, q, 10*time.Hour, "a1")
		if err := q.Close(); err != nil {
			t.Fatal(err)
		}
		q = open(t, dir, peerqueue.Options{})
	}
}

func TestFailedAppend(t *testing.T) {
	for _, test := range []struct {
		name  string
		errno syscall.Errno
		kind  admissionstate.Kind
		// write is what the failing write does to the file.
		write    func(*os.File, []byte)
		segments int
	}{
		{"no space", syscall.ENOSPC, admissionstate.Temporary, func(*os.File, []byte) {}, 1},
		{"short write", syscall.ENOSPC, admissionstate.Temporary, func(f *os.File, p []byte) { _, _ = f.Write(p[:20]) }, 1},
		{"I/O error", syscall.EIO, admissionstate.Permanent, func(f *os.File, p []byte) { _, _ = f.Write(p[:20]) }, 1},
		{"failed cut", syscall.ENOSPC, admissionstate.Temporary, func(f *os.File, p []byte) {
			_, _ = f.Write(p[:20])
			_ = f.Close() // So the cut fails.
		}, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "peer")
			fail := false
			q := open(t, dir, peerqueue.Options{Write: func(f *os.File, p []byte) (int, error) {
				if !fail {
					return f.Write(p)
				}
				test.write(f, p)
				return 0, &os.PathError{Op: "write", Path: f.Name(), Err: test.errno}
			}})
			add(t, q, 0, "a1", "a2")
			fail = true
			if err := q.Append(entry("lost", 0)); admissionstate.Classify(err) != test.kind {
				t.Fatalf("Append = %v, which counts as %v; want %v", err, admissionstate.Classify(err), test.kind)
			}
			want(t, "Read after the failure", read(t, dir), "a1 a2")
			want(t, "Take after the failure", take(t, q, 1), "a1")
			fail = false
			add(t, q, 0, "b1")
			if n := len(files(t, dir)); n != test.segments {
				t.Fatalf("%d segments; want %d", n, test.segments)
			}
			expected, again := "a2 b1", "a1 a2 b1"
			if test.segments == 2 {
				expected, again = "b1 a2", "b1 a1 a2"
			}
			want(t, "Take after the next append", take(t, q, 10), expected)
			want(t, "Read after the next append", read(t, dir), again)
			want(t, "after opening again", take(t, open(t, dir, peerqueue.Options{}), 10), again)
		})
	}
}

// Without space for a new segment, queuing resumes when there is some.
func TestFailedNewSegment(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "queues")
	q := open(t, filepath.Join(parent, "peer"), peerqueue.Options{})
	if err := q.Append(entry("lost", 0)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Append without a place for the directory = %v", err)
	}
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	add(t, q, 0, "a1")
	want(t, "Take", take(t, q, 10), "a1")
}

func TestSync(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "peer")
	var synced []string
	var failure error
	options := peerqueue.Options{FileSync: func(f *os.File) error {
		synced = append(synced, f.Name())
		return failure
	}}
	q := open(t, dir, options)
	var syncs int64 // of q
	check := func(what string, paths ...string) {
		t.Helper()
		if q.Changed() != (len(paths) > 0) {
			t.Errorf("%s: Changed is %v", what, q.Changed())
		}
		synced = nil
		if err := q.Sync(); err != nil {
			t.Fatal(err)
		}
		slices.Sort(synced)
		slices.Sort(paths)
		if !slices.Equal(synced, paths) {
			t.Errorf("%s: synced %q, want %q", what, synced, paths)
		}
		if q.Changed() {
			t.Errorf("%s: changed after the sync", what)
		}
		if len(paths) > 0 {
			syncs++
		}
		if got := q.SyncDurations().Count; got != syncs {
			t.Errorf("%s: %d syncs counted, want %d", what, got, syncs)
		}
	}
	add(t, q, 0, "a1")
	first := newest(t, dir)
	check("a new queue", first, dir, parent)
	check("nothing new")
	add(t, q, 0, "a2")
	check("an old file", first)
	add(t, q, 0, "a3")
	add(t, q, time.Hour, "b1")
	second := newest(t, dir)
	check("a closed segment and a new one", first, second, dir, parent)
	_ = q.Close()
	q, syncs = open(t, dir, options), 0
	check("what an earlier process may not have synced", first, second, dir, parent)

	add(t, q, time.Hour, "b2")
	failure = &os.PathError{Op: "sync", Path: second, Err: syscall.EIO}
	for range 2 {
		if err := q.Sync(); !errors.Is(err, syscall.EIO) {
			t.Fatalf("a failed sync = %v; want EIO", err)
		}
		if !q.Changed() {
			t.Fatal("unchanged after a failed sync")
		}
		failure = nil // It stays failed.
	}
}

// The other tests replace the sync. That of the platform must work for
// directories as well.
func TestSyncToTheDisk(t *testing.T) {
	q, err := peerqueue.Open(filepath.Join(t.TempDir(), "peer"), peerqueue.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	add(t, q, 0, "a1")
	if err := q.Sync(); err != nil || q.Changed() {
		t.Fatalf("Sync: %v, changed %v", err, q.Changed())
	}
}

// A queue that is closed and deleted while it is synced has not failed.
func TestCloseDuringASync(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "peer")
	var q *peerqueue.Queue
	q = open(t, dir, peerqueue.Options{FileSync: func(f *os.File) error {
		_ = q.Close()
		_ = os.RemoveAll(dir)
		return &os.PathError{Op: "sync", Path: f.Name(), Err: syscall.EIO}
	}})
	add(t, q, 0, "a1")
	if err := q.Sync(); err != nil {
		t.Error(err)
	}
}

// Without a free file descriptor nothing can be synced. That loses nothing, so it
// is no failure: the next sync tries again.
func TestSyncWithTooManyOpenFiles(t *testing.T) {
	var synced int
	q := open(t, filepath.Join(t.TempDir(), "peer"), peerqueue.Options{FileSync: func(*os.File) error {
		synced++
		return nil
	}})
	add(t, q, 0, "a1")
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &limit); err != nil {
		t.Fatal(err)
	}
	none := limit
	none.Cur = 3
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &none); err != nil {
		t.Fatal(err)
	}
	err := q.Sync()
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &limit); err != nil {
		t.Fatal(err)
	}
	if err != nil || synced != 0 || !q.Changed() {
		t.Fatalf("sync without a file descriptor: %v, %d files synced, changed %v; want it to wait", err, synced, q.Changed())
	}
	if err := q.Sync(); err != nil || synced != 3 || q.Changed() {
		t.Errorf("the next sync: %v, %d files synced, changed %v; want the segment and two directories", err, synced, q.Changed())
	}
}

// Without a free file descriptor no segment can be read. Take says so only if it has
// nothing to return, and the next one finds what is there.
func TestTakeWithTooManyOpenFiles(t *testing.T) {
	q := open(t, filepath.Join(t.TempDir(), "peer"), peerqueue.Options{})
	add(t, q, 0, "a1", "a2")
	q.Release(take(t, q, 1))
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &limit); err != nil {
		t.Fatal(err)
	}
	none := limit
	none.Cur = 3
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &none); err != nil {
		t.Fatal(err)
	}
	some, someErr := q.Take(start, time.Time{}, 10)
	nothing, nothingErr := q.Take(start, time.Time{}, 10)
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &limit); err != nil {
		t.Fatal(err)
	}
	if someErr != nil {
		t.Errorf("Take with an entry that is known = %v", someErr)
	}
	want(t, "Take with an entry that is known", some, "a1")
	if !errors.Is(nothingErr, syscall.EMFILE) || len(nothing) != 0 {
		t.Errorf("Take with nothing to return = %d entries, %v; want EMFILE", len(nothing), nothingErr)
	}
	want(t, "the next Take", take(t, q, 10), "a2")
}

// Files that are not of the queue are left alone, and nobody is told of them.
func TestForeignFiles(t *testing.T) {
	log := captureLog(t)
	dir := filepath.Join(t.TempDir(), "peer")
	q := open(t, dir, peerqueue.Options{})
	add(t, q, 0, "a1")
	if err := q.Close(); err != nil {
		t.Fatal(err)
	}
	foreign := []string{"notes.txt", "notes.segment", ".segment", "123", "123.segment.old"}
	for _, name := range foreign {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("not a queue\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	want(t, "Read", read(t, dir), "a1")
	q = open(t, dir, peerqueue.Options{})
	want(t, "Take", take(t, q, 10), "a1")
	if _, err := q.Purge(nil); err != nil {
		t.Fatal(err)
	}
	left := files(t, dir)
	for _, name := range foreign {
		if left[name] != "not a queue\n" {
			t.Errorf("%s was changed or deleted", name)
		}
	}
	if len(left) != len(foreign) {
		t.Errorf("a purge leaves %q", slices.Sorted(maps.Keys(left)))
	}
	if log.Len() != 0 {
		t.Errorf("logged:\n%s", log)
	}
}

func TestAppendsDoNotWaitForASync(t *testing.T) {
	syncing, finish := make(chan struct{}), make(chan struct{})
	q := open(t, filepath.Join(t.TempDir(), "peer"), peerqueue.Options{FileSync: func(*os.File) error {
		syncing <- struct{}{}
		<-finish
		return nil
	}})
	add(t, q, 0, "a1")
	done := make(chan error)
	go func() { done <- q.Sync() }()
	<-syncing
	add(t, q, 0, "a2")
	add(t, q, time.Hour, "b1")
	want(t, "Take during the sync", take(t, q, 10), "b1 a1 a2")
	close(finish)
	<-syncing // The two directories.
	<-syncing
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !q.Changed() {
		t.Error("the sync counts for appends that came after it began")
	}
}

func TestReadBesideAnOpenQueue(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "peer")
	q := open(t, dir, peerqueue.Options{Write: func(f *os.File, p []byte) (int, error) {
		n, err := f.Write(p[:30])
		if err != nil {
			return n, err
		}
		before := files(t, dir)
		for _, e := range read(t, dir) {
			if e.MessageID == entry("b2", 0).MessageID {
				t.Error("Read returned an entry before it was written")
			}
		}
		if !maps.Equal(files(t, dir), before) {
			t.Error("Read changed a file")
		}
		m, err := f.Write(p[30:])
		return n + m, err
	}})
	add(t, q, 0, "a1")
	add(t, q, time.Hour, "b1", "b2")
	want(t, "Take", take(t, q, 1), "b1")
	want(t, "Read", read(t, dir), "b1 b2 a1")
	want(t, "Take after Read", take(t, q, 10), "b2 a1")
}

func TestConcurrentUse(t *testing.T) {
	const writers, each = 8, 50
	dir := filepath.Join(t.TempDir(), "peer")
	q := open(t, dir, peerqueue.Options{SegmentSize: 8000})
	var running sync.WaitGroup
	for w := range writers {
		running.Go(func() {
			for i := range each {
				if err := q.Append(entry(fmt.Sprintf("%d.%d", w, i), 0)); err != nil {
					t.Error(err)
				}
			}
		})
	}
	var mu sync.Mutex
	offered := map[string]int{}
	offer := func(entries []peerqueue.Entry) {
		mu.Lock()
		defer mu.Unlock()
		for _, e := range entries {
			offered[e.MessageID]++
		}
	}
	for range 4 {
		running.Go(func() {
			for range 25 {
				entries, err := q.Take(start, time.Time{}, 10)
				if err != nil {
					t.Error(err)
				}
				half := len(entries) / 2
				offer(entries[:half])
				q.Settle(entries[:half])
				q.Release(entries[half:])
				if err := q.Sync(); err != nil {
					t.Error(err)
				}
			}
		})
	}
	running.Wait()
	offer(take(t, q, writers*each))
	for id, n := range offered {
		if n != 1 {
			t.Errorf("%s was offered %d times", id, n)
		}
	}
	if len(offered) != writers*each {
		t.Errorf("offered %d entries; want %d", len(offered), writers*each)
	}
}

func benchmarkAppend(b *testing.B, parallel bool) {
	q := open(b, filepath.Join(b.TempDir(), "peer"), peerqueue.Options{})
	e := entry("article", 0)
	add := func() {
		if err := q.Append(e); err != nil {
			b.Error(err)
		}
	}
	if !parallel {
		for b.Loop() {
			add()
		}
		return
	}
	b.SetParallelism(8)
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			add()
		}
	})
}

func BenchmarkAppend(b *testing.B)         { benchmarkAppend(b, false) }
func BenchmarkAppendParallel(b *testing.B) { benchmarkAppend(b, true) }
