package peerqueue_test

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/peerqueue"
	"github.com/isotopp/gonn/internal/spool"
)

func wantWaiting(t testing.TB, q *peerqueue.Queue, n int) {
	t.Helper()
	if got := q.Waiting(time.Time{}); got != n {
		t.Fatalf("%d entries wait; want %d", got, n)
	}
}

func syncQueue(t testing.TB, q *peerqueue.Queue) {
	t.Helper()
	if err := q.Sync(); err != nil {
		t.Fatal(err)
	}
}

// count returns how many files in dir have the suffix.
func count(t testing.TB, dir, suffix string) int {
	t.Helper()
	n := 0
	for name := range files(t, dir) {
		if strings.HasSuffix(name, suffix) {
			n++
		}
	}
	return n
}

// diskFull fails writes while it is true.
type diskFull bool

func (full *diskFull) write(f *os.File, p []byte) (int, error) {
	if *full {
		return 0, &os.PathError{Op: "write", Path: f.Name(), Err: syscall.ENOSPC}
	}
	return f.Write(p)
}

func TestSettledEntriesStayAway(t *testing.T) {
	for _, ending := range []string{"Close", "a crash after Sync"} {
		t.Run(ending, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "peer")
			q := open(t, dir, peerqueue.Options{})
			add(t, q, 0, "a1", "a2", "a3", "a4", "a5", "a6")
			taken := take(t, q, 5)
			q.Settle(taken[:1])
			q.Settle(taken[2:3])
			q.Defer(taken[3:4], start.Add(time.Hour))
			q.Release(taken[4:5])
			wantWaiting(t, q, 4)
			if !q.Changed() {
				t.Error("no change after Settle")
			}
			if ending == "Close" {
				if err := q.Close(); err != nil {
					t.Fatal(err)
				}
			} else {
				syncQueue(t, q)
				if q.Changed() {
					t.Error("changed after Sync")
				}
				q.Settle(taken[1:2]) // Not saved.
			}
			want(t, "Read", read(t, dir), "a2 a4 a5 a6")
			q = open(t, dir, peerqueue.Options{})
			wantWaiting(t, q, 4)
			again := take(t, q, 10)
			want(t, "Take", again, "a2 a4 a5 a6")
			if again[0].Sequence != taken[1].Sequence {
				t.Error("the sequence of an entry has changed")
			}
		})
	}
}

func TestDeferredEntries(t *testing.T) {
	q := open(t, filepath.Join(t.TempDir(), "peer"), peerqueue.Options{MaxDeferred: 3})
	add(t, q, 0, "a1", "a2", "a3", "a4", "a5")
	taken := take(t, q, 3)
	q.Defer(taken[:2], start.Add(2*time.Second))
	want(t, "below the limit", take(t, q, 1), "a4")
	q.Defer(taken[2:], start.Add(time.Second))
	want(t, "at the limit", take(t, q, 10), "")
	wantWaiting(t, q, 5)
	entries, err := q.Take(start.Add(time.Second), time.Time{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "at the limit, when the first is due", entries, "a3")
	q.Defer(entries, start.Add(3*time.Second))
	entries, err = q.Take(start.Add(time.Minute), time.Time{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "at the limit, when all are due", entries, "a1 a2 a3")
	q.Settle(entries[:1])
	want(t, "below the limit again", take(t, q, 10), "a5")
}

// Entries that were deferred come after all others, the one that waited longest
// first, and one that is to be alone comes alone.
func TestDeferredEntriesComeLast(t *testing.T) {
	q := open(t, filepath.Join(t.TempDir(), "peer"), peerqueue.Options{})
	add(t, q, 0, "a1", "a2", "a3")
	add(t, q, time.Hour, "b1", "b2", "b3")
	taken := take(t, q, 5)
	want(t, "Take", taken, "b1 b2 b3 a1 a2")
	taken[1].Alone = true
	q.Defer(taken[:1], start.Add(-time.Second))
	q.Defer(taken[1:2], start.Add(-2*time.Second))
	q.Defer(taken[2:4], start.Add(-3*time.Second))
	q.Release(taken[4:])
	first := take(t, q, 10)
	want(t, "before the one alone", first, "a2 a3 a1 b3")
	q.Release(first)
	want(t, "the same after Release", take(t, q, 10), "a2 a3 a1 b3")
	want(t, "alone", take(t, q, 10), "b2")
	want(t, "the last", take(t, q, 10), "b1")
}

// Entries past the window do not count once all of their segment is, also after a
// restart and while nobody expires them.
func TestWaitingWithinTheWindow(t *testing.T) {
	dir, q := twoSegments(t, peerqueue.Options{})
	for range 2 {
		for _, test := range []struct {
			cutoff time.Duration
			n      int
		}{{-time.Second, 4}, {0, 4}, {time.Minute, 1}, {time.Hour, 0}} {
			if n := q.Waiting(start.Add(test.cutoff)); n != test.n {
				t.Errorf("%d wait with the cutoff %v after the start; want %d", n, test.cutoff, test.n)
			}
		}
		if err := q.Close(); err != nil {
			t.Fatal(err)
		}
		q = open(t, dir, peerqueue.Options{})
	}
}

// What was settled or purged does not come back, whatever is called for it.
func TestEntriesGivenBackTooLate(t *testing.T) {
	q := open(t, filepath.Join(t.TempDir(), "peer"), peerqueue.Options{})
	add(t, q, 0, "a1", "a2", "a3", "a4")
	taken := take(t, q, 3)
	q.Settle(taken[:1])
	q.Settle(taken[:1])
	q.Release(taken[:1])
	q.Defer(taken[:1], start)
	q.Defer(taken[1:2], start)
	q.Defer(taken[1:2], start)
	wantWaiting(t, q, 3)
	want(t, "Take", take(t, q, 10), "a4 a2")
	if n, err := q.Purge([]int64{taken[2].Sequence}); n != 2 || err != nil {
		t.Fatalf("Purge = %d, %v; want 2", n, err)
	}
	q.Release(taken)
	wantWaiting(t, q, 1)
	want(t, "Take after Purge", take(t, q, 10), "a3")
}

// Without good progress, all of the segment is offered again.
func TestDamagedProgress(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "peer")
	q := open(t, dir, peerqueue.Options{})
	add(t, q, 0, "a1", "a2", "a3")
	q.Settle(take(t, q, 2)[:1])
	if err := q.Close(); err != nil {
		t.Fatal(err)
	}
	path := strings.TrimSuffix(newest(t, dir), ".segment") + ".progress"
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	damaged := map[string]string{
		"a changed digit": strings.Replace(string(data), " ", " 1", 1),
		"zeros":           strings.Repeat("\x00", len(data)),
	}
	for cut := range len(data) - 1 { // Without the line end it is still whole.
		damaged[fmt.Sprintf("cut off at byte %d", cut)] = string(data[:cut])
	}
	for what, text := range damaged {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		want(t, what, read(t, dir), "a1 a2 a3")
	}
	want(t, "Take", take(t, open(t, dir, peerqueue.Options{}), 10), "a1 a2 a3")
	if n := count(t, dir, ".progress"); n != 0 {
		t.Error("Open left the damaged progress")
	}
}

// A crash can leave the progress of a deleted segment, or an unfinished file.
func TestProgressOfADeletedSegment(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "peer")
	q := open(t, dir, peerqueue.Options{})
	add(t, q, 0, "a1", "a2")
	q.Settle(take(t, q, 1))
	if err := q.Close(); err != nil {
		t.Fatal(err)
	}
	segment := newest(t, dir)
	if err := os.Remove(segment); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.progress"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	// The clock went back, so the next segment has the same name.
	for range 2 {
		q = open(t, dir, peerqueue.Options{})
		if n := count(t, dir, ".progress"); n != 0 {
			t.Fatalf("Open left %d progress files", n)
		}
		if len(read(t, dir)) == 0 {
			add(t, q, 0, "b1", "b2")
		}
		if newest(t, dir) != segment {
			t.Fatal("the new segment has another name")
		}
		want(t, "Read", read(t, dir), "b1 b2")
	}
}

// After a power loss a segment can be shorter than its progress says.
func TestSegmentShorterThanItsProgress(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "peer")
	q := open(t, dir, peerqueue.Options{})
	add(t, q, 0, "a1", "a2", "a3")
	q.Settle(take(t, q, 3)[1:])
	if err := q.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(newest(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(newest(t, dir), info.Size()-5); err != nil {
		t.Fatal(err)
	}
	want(t, "Read", read(t, dir), "a1 a2")
	q = open(t, dir, peerqueue.Options{})
	wantWaiting(t, q, 2)
	add(t, q, 0, "b1", "b2")
	want(t, "after another crash", take(t, open(t, dir, peerqueue.Options{}), 10), "a1 a2 b1 b2")
}

// twoSegments has a1, a2 and a3 in a segment, and later1 in the next.
func twoSegments(t *testing.T, options peerqueue.Options) (string, *peerqueue.Queue) {
	dir := filepath.Join(t.TempDir(), "peer")
	q := open(t, dir, options)
	add(t, q, 0, "a1", "a2")
	add(t, q, time.Minute, "a3")
	add(t, q, time.Hour, "later1")
	return dir, q
}

func wantSegments(t *testing.T, dir string, n int) {
	t.Helper()
	if got := count(t, dir, ".segment"); got != n {
		t.Fatalf("%d segments; want %d", got, n)
	}
}

func TestSettledSegmentIsDeleted(t *testing.T) {
	dir, q := twoSegments(t, peerqueue.Options{})
	taken := take(t, q, 10)
	want(t, "Take", taken, "later1 a1 a2 a3")
	q.Settle(taken[:3])
	syncQueue(t, q)
	wantSegments(t, dir, 2) // a3 keeps it, and appends go to the other.
	q.Defer(taken[3:], start)
	wantSegments(t, dir, 2)
	last, err := q.Take(start.Add(time.Hour), time.Time{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "the last", last, "a3")
	q.Settle(last)
	wantSegments(t, dir, 1)
	if _, err := q.Take(start.Add(119*time.Minute), time.Time{}, 1); err != nil {
		t.Fatal(err)
	}
	wantSegments(t, dir, 1)
	if _, err := q.Take(start.Add(2*time.Hour), time.Time{}, 1); err != nil {
		t.Fatal(err)
	}
	if left := files(t, dir); len(left) != 0 {
		t.Fatalf("an idle queue leaves %q", slices.Collect(maps.Keys(left)))
	}
	add(t, q, 2*time.Hour, "b1")
	want(t, "afterwards", read(t, dir), "b1")
}

// A file that cannot be deleted holds up nobody. It goes once it can be deleted, and
// what is settled in it does not come back.
func TestSettledSegmentThatCannotBeDeleted(t *testing.T) {
	dir, q := twoSegments(t, peerqueue.Options{})
	paths, err := filepath.Glob(filepath.Join(dir, "*.segment"))
	if err != nil || len(paths) != 2 {
		t.Fatalf("segments %q, %v; want two", paths, err)
	}
	taken := take(t, q, 10)
	want(t, "Take", taken, "later1 a1 a2 a3")
	// A directory with a file in it can be opened, but not deleted.
	repair := breakSegment(t, paths[0])
	inside := filepath.Join(paths[0], "file")
	if err := os.WriteFile(inside, nil, 0600); err != nil {
		t.Fatal(err)
	}
	q.Settle(taken[1:])
	wantWaiting(t, q, 1)
	add(t, q, time.Hour, "later2")
	want(t, "Take beside the file", take(t, q, 10), "later2")
	if n, err := q.Expire(start.Add(-time.Hour), func(spool.Token) bool { return false }); n != 0 || err == nil {
		t.Errorf("Expire = %d, %v; want an error, since a file is left", n, err)
	}
	if err := os.Remove(inside); err != nil {
		t.Fatal(err)
	}
	repair()
	want(t, "Take when the file can be deleted", take(t, q, 10), "")
	wantSegments(t, dir, 1)
	wantWaiting(t, q, 2)
}

// An entry that would have come alone, and is too old now, does not keep the next
// ones from their turn.
func TestOldEntryAloneIsSettled(t *testing.T) {
	q := open(t, filepath.Join(t.TempDir(), "peer"), peerqueue.Options{})
	add(t, q, 0, "old")
	add(t, q, time.Minute, "a1", "a2")
	taken := take(t, q, 10)
	want(t, "Take", taken, "old a1 a2")
	taken[0].Alone = true
	q.Defer(taken[:1], start.Add(time.Minute))
	q.Defer(taken[1:], start.Add(2*time.Minute))
	entries, err := q.Take(start.Add(time.Hour), start, 10)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "Take with a cutoff", entries, "a1 a2")
	wantWaiting(t, q, 2)
}

func TestTakeSettlesOldEntries(t *testing.T) {
	dir, q := twoSegments(t, peerqueue.Options{})
	taken := take(t, q, 2)
	want(t, "Take", taken, "later1 a1")
	q.Defer(taken[1:], start)
	entries, err := q.Take(start, start, 10)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "Take with a cutoff", entries, "a3")
	syncQueue(t, q)
	want(t, "Read", read(t, dir), "later1 a3")
	q.Release(entries)
	entries, err = q.Take(start, start.Add(time.Minute), 10)
	if err != nil || len(entries) != 0 {
		t.Fatalf("Take returns %v, %v; want nothing", entries, err)
	}
	wantWaiting(t, q, 1)
	wantSegments(t, dir, 1)
}

func TestExpire(t *testing.T) {
	isA := func(token spool.Token) bool { return token.Length == 2 }
	none := func(spool.Token) bool { return false }
	for _, test := range []struct {
		name     string
		cutoff   time.Time
		gone     func(spool.Token) bool
		expected int
		dropped  [2]int // Too old, and gone.
	}{
		{"all old", start.Add(time.Minute), none, 3, [2]int{3, 0}},
		{"some old", start, none, 0, [2]int{}},
		{"all gone", time.Time{}, isA, 3, [2]int{0, 3}},
		{"old or gone", start, func(token spool.Token) bool { return token.Position == 3 }, 3, [2]int{2, 1}},
		{"everything", start.Add(time.Hour), none, 4, [2]int{4, 0}},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "peer")
			var dropped [2]int
			q := open(t, dir, peerqueue.Options{Dropped: func(expired, gone int) { dropped[0] += expired; dropped[1] += gone }})
			for i, after := range []time.Duration{0, 0, time.Minute, time.Hour} {
				e := entry([]string{"a1", "a2", "a3", "later1"}[i], after)
				e.Token.Position = int64(i + 1)
				if err := q.Append(e); err != nil {
					t.Fatal(err)
				}
			}
			taken := take(t, q, 2)
			want(t, "Take", taken, "later1 a1")
			if n, err := q.Expire(test.cutoff, test.gone); n != 0 || err != nil {
				t.Fatalf("Expire with an entry of each segment taken = %d, %v", n, err)
			}
			q.Defer(taken, start.Add(time.Hour))
			if n, err := q.Expire(test.cutoff, test.gone); n != test.expected || err != nil {
				t.Fatalf("Expire = %d, %v; want %d", n, err, test.expected)
			}
			if dropped != test.dropped {
				t.Errorf("dropped %v, too old and gone; want %v", dropped, test.dropped)
			}
			wantWaiting(t, q, 4-test.expected)
			wantSegments(t, dir, []int{2, 0, 0, 1, 0}[test.expected])
		})
	}
}

// Deleting files works on a full disk, and a progress file that cannot be
// written is no failure. A purge holds also if gonn is killed right after it.
func TestFullDisk(t *testing.T) {
	var full diskFull
	dir, q := twoSegments(t, peerqueue.Options{Write: full.write})
	taken := take(t, q, 2)
	want(t, "Take", taken, "later1 a1")
	full = true
	q.Settle(taken[1:])
	syncQueue(t, q)
	if !q.Changed() {
		t.Error("nothing is left to do, although the progress was not saved")
	}
	want(t, "Read without the progress", read(t, dir), "later1 a1 a2 a3")
	if n := count(t, dir, ".progress"); n != 0 {
		t.Errorf("%d progress files after a failed write", n)
	}
	q.Settle(take(t, q, 10))
	wantSegments(t, dir, 1)
	if n, err := q.Purge([]int64{taken[0].Sequence}); n != 0 || err != nil {
		t.Fatalf("Purge = %d, %v", n, err)
	}
	q.Release(taken)
	if n, err := q.Expire(start.Add(time.Hour), nil); n != 1 || err != nil {
		t.Fatalf("Expire = %d, %v", n, err)
	}
	wantSegments(t, dir, 0)

	full = false
	add(t, q, time.Hour, "b1", "b2")
	add(t, q, 2*time.Hour, "c1", "c2")
	full = true
	if n, err := q.Purge(nil); n != 4 || err != nil {
		t.Fatalf("Purge = %d, %v", n, err)
	}
	want(t, "Read after a purge", read(t, dir), "")
	full = false
	add(t, q, 2*time.Hour, "d1", "d2", "d3")
	if n, err := q.Purge([]int64{take(t, q, 2)[1].Sequence}); n != 2 || err != nil {
		t.Fatalf("Purge = %d, %v", n, err)
	}
	want(t, "Read after a purge beside a transfer", read(t, dir), "d2")
}

func TestProgressThatFailsForGood(t *testing.T) {
	fail := false
	q := open(t, filepath.Join(t.TempDir(), "peer"), peerqueue.Options{Write: func(f *os.File, p []byte) (int, error) {
		if fail {
			return 0, &os.PathError{Op: "write", Path: f.Name(), Err: syscall.EIO}
		}
		return f.Write(p)
	}})
	add(t, q, 0, "a1", "a2")
	q.Settle(take(t, q, 1))
	fail = true
	if err := q.Sync(); !errors.Is(err, syscall.EIO) {
		t.Fatalf("Sync = %v; want EIO", err)
	}
}

// Delivery can end after the queue was closed, and opened again.
func TestCallsAfterClose(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "peer")
	old := open(t, dir, peerqueue.Options{})
	add(t, old, 0, "a1")
	taken := take(t, old, 1)
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	q := open(t, dir, peerqueue.Options{})
	add(t, q, 0, "a2")
	before := files(t, dir)
	old.Settle(taken)
	if err := old.Close(); err != nil {
		t.Error(err)
	}
	if err := old.Sync(); err != nil {
		t.Error(err)
	}
	_, takeErr := old.Take(start, time.Time{}, 1)
	_, purgeErr := old.Purge(nil)
	for _, err := range []error{takeErr, purgeErr} {
		if !errors.Is(err, fs.ErrClosed) {
			t.Errorf("after Close: %v; want ErrClosed", err)
		}
	}
	if !maps.Equal(files(t, dir), before) {
		t.Error("the old queue changed the files of the new one")
	}
}

// Read works while segments go and progress files are replaced, and returns
// nothing that was settled before the last sync.
func TestReadWhileEntriesAreSettled(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "peer")
	q := open(t, dir, peerqueue.Options{SegmentSize: 500})
	const n = 300
	for i := range n {
		add(t, q, 0, fmt.Sprintf("%03d", i))
	}
	reading := make(chan struct{})
	go func() {
		defer close(reading)
		for left := n; left > 0; {
			entries, err := peerqueue.Read(dir)
			if err != nil {
				t.Error(err)
				return
			}
			if len(entries) > left {
				t.Errorf("Read returned %d entries after %d", len(entries), left)
			}
			left = len(entries)
		}
	}()
	for q.Waiting(time.Time{}) > 0 {
		q.Settle(take(t, q, 3))
		syncQueue(t, q)
	}
	<-reading
}

func BenchmarkOpenMillion(b *testing.B) {
	dir := filepath.Join(b.TempDir(), "peer")
	q := open(b, dir, peerqueue.Options{})
	const n = 1_000_000
	for range n {
		add(b, q, 0, "0123456789abcdef0123456789abcdef")
	}
	_ = q.Close()
	for b.Loop() {
		if q := open(b, dir, peerqueue.Options{}); q.Waiting(time.Time{}) != n {
			b.Fatal(q.Waiting(time.Time{}))
		}
	}
}
