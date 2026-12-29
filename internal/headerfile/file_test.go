package headerfile

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// testOptions make segments of three blocks, each of about 20 rows.
var testOptions = Options{BlockSize: 2 << 10, SegmentBlocks: 3}

var testStart = time.Unix(1_800_000_000, 0)

func testRow(id int64) Row {
	arrived := testStart.Add(time.Duration(id) * time.Hour)
	return Row{
		ID: id, Arrived: arrived, Posted: arrived, MessageID: testID(id), Groups: []Group{{"de.test", id}},
		Subject: fmt.Sprintf("Subject %04d", id), Name: "Jürgen", Address: "j@example.net",
	}
}

func testID(id int64) string { return fmt.Sprintf("<%d@x>", id) }

func openTest(t testing.TB, dir string) *File {
	t.Helper()
	f, err := Open(dir, testOptions)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

// appendTest appends the rows after the last one, up to a history ID.
func appendTest(t testing.TB, f *File, to int64) {
	t.Helper()
	for id := f.Stats().Last + 1; id <= to; id++ {
		if err := f.Append(testRow(id)); err != nil {
			t.Fatal(err)
		}
	}
}

// filledTest makes a file of three full segments and a part of a fourth, and
// closes it.
func filledTest(t testing.TB) (dir string, stats Stats) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "headers")
	f := openTest(t, dir)
	for f.Stats().Bytes < 11*int64(testOptions.BlockSize) {
		appendTest(t, f, f.Stats().Last+1)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return dir, f.Stats()
}

func find(t testing.TB, f *File, q Query) []Hit {
	t.Helper()
	hits, err := f.Search(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	return hits
}

func ids(hits []Hit) []int64 {
	var ids []int64
	for _, hit := range hits {
		ids = append(ids, hit.ID)
	}
	return ids
}

// from returns the history IDs from high down to low.
func from(high, low int64) []int64 {
	var ids []int64
	for id := high; id >= low; id-- {
		ids = append(ids, id)
	}
	return ids
}

func all(t testing.TB, f *File) []int64 {
	t.Helper()
	return ids(find(t, f, Query{Limit: math.MaxInt}))
}

func segmentPath(dir string, number int64) string { return filepath.Join(dir, segmentName(number)) }

func damageFile(t testing.TB, path string, at int) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data[at] ^= 0x10
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestEmptyFile(t *testing.T) {
	t.Parallel()
	f := openTest(t, filepath.Join(t.TempDir(), "a", "headers"))
	if got := all(t, f); got != nil {
		t.Errorf("found %v", got)
	}
	if stats := f.Stats(); stats != (Stats{}) {
		t.Errorf("%+v", stats)
	}
	if hits, err := f.Thread(t.Context(), []string{"<a@x>"}, 10); len(hits) > 0 || err != nil {
		t.Errorf("a thread of %v, %v", hits, err)
	}
	if err := errors.Join(f.Sync(), f.DeleteBefore(5)); err != nil {
		t.Error(err)
	}
}

// Rows are found before they are in a segment, and those that were not in a full
// block are appended again after the file was closed.
func TestReopen(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "headers")
	f := openTest(t, dir)
	appendTest(t, f, 5)
	if got := all(t, f); !slices.Equal(got, from(5, 1)) {
		t.Errorf("found %v in memory", got)
	}
	if err := f.Sync(); err != nil {
		t.Fatal(err)
	}
	if stats := f.Stats(); stats.Last != 5 || stats.Durable != 0 || stats.Rows != 5 || stats.Bytes != 0 {
		t.Errorf("after Sync %+v", stats)
	}
	for range 3 { // Closing again and again leaves no more blocks.
		appendTest(t, f, 120)
		before := f.Stats()
		if before.Segments != 2 || before.Rows != 120 || !before.Oldest.Equal(testRow(1).Arrived) || !before.Newest.Equal(testRow(120).Arrived) {
			t.Errorf("%+v", before)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		f = openTest(t, dir)
		stats := f.Stats()
		if stats.Last != stats.Durable || stats.Last < 60 || stats.Last >= 120 || stats.Bytes != before.Bytes || stats.Rows != int(stats.Last) {
			t.Errorf("before %+v, and open again %+v", before, stats)
		}
		if got := all(t, f); !slices.Equal(got, from(stats.Last, 1)) {
			t.Errorf("found %v after %+v", got, stats)
		}
	}
	for path, mode := range map[string]os.FileMode{dir: 0o700, segmentPath(dir, 1): 0o600} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != mode {
			t.Errorf("%s: %v, %v", path, info.Mode(), err)
		}
	}
}

func TestSyncMakesBlocksDurable(t *testing.T) {
	t.Parallel()
	f := openTest(t, t.TempDir())
	for f.Stats().Bytes == 0 {
		appendTest(t, f, f.Stats().Last+1)
	}
	if stats := f.Stats(); stats.Durable != 0 {
		t.Errorf("%d is durable before Sync", stats.Durable)
	}
	if err := f.Sync(); err != nil {
		t.Fatal(err)
	}
	if stats := f.Stats(); stats.Durable != stats.Last-1 {
		t.Errorf("%d is durable of %d", stats.Durable, stats.Last)
	}
}

func TestAppendRefusesOldRows(t *testing.T) {
	t.Parallel()
	f := openTest(t, t.TempDir())
	appendTest(t, f, 30)
	for _, id := range []int64{-1, 0, 5, 30} {
		if err := f.Append(testRow(id)); !errors.Is(err, ErrOrder) {
			t.Errorf("row %d: %v", id, err)
		}
	}
	if err := f.Append(testRow(40)); err != nil { // IDs can have gaps.
		t.Error(err)
	}
	if got := all(t, f); !slices.Equal(got, append([]int64{40}, from(30, 1)...)) {
		t.Errorf("found %v", got)
	}
}

func TestClosed(t *testing.T) {
	t.Parallel()
	f := openTest(t, t.TempDir())
	if err := errors.Join(f.Close(), f.Close()); err != nil {
		t.Fatal(err)
	}
	_, searched := f.Search(t.Context(), Query{Limit: 1})
	_, thread := f.Thread(t.Context(), nil, 1)
	for what, err := range map[string]error{
		"Search": searched, "Thread": thread, "Append": f.Append(testRow(1)), "Sync": f.Sync(), "DeleteBefore": f.DeleteBefore(1),
	} {
		if !errors.Is(err, ErrClosed) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

// After a write that failed, as on a full disk, the same row can be appended
// again, and nothing is lost.
func TestAppendAfterFailedWrite(t *testing.T) {
	t.Parallel()
	dir, full := t.TempDir(), false
	options := testOptions
	options.WriteAt = func(file *os.File, data []byte, at int64) (int, error) {
		if full {
			n, _ := file.WriteAt(data[:100], at)
			return n, errors.New("disk full")
		}
		return file.WriteAt(data, at)
	}
	f, err := Open(dir, options)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	failed := 0
	for id := int64(1); id <= 200; id++ {
		full = true
		if f.Append(testRow(id)) != nil {
			failed++
			if got := all(t, f); !slices.Equal(got, from(id-1, 1)) {
				t.Fatalf("found %v after row %d failed", got, id)
			}
			full = false
			if err := f.Append(testRow(id)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := all(t, f); failed < 4 || !slices.Equal(got, from(200, 1)) {
		t.Errorf("%d writes failed, found %v", failed, got)
	}
}

// Whatever the newest segment lacks or has too much, it is cut before that, and
// the rest is appended again.
func TestTornEnd(t *testing.T) {
	t.Parallel()
	size := int64(testOptions.BlockSize)
	for name, tear := range map[string]func(path string) error{
		"a part of a block": func(path string) error { return os.Truncate(path, 2*size-100) },
		"zeros behind":      func(path string) error { return os.Truncate(path, 3*size) },
		"some bytes behind": func(path string) error { return os.Truncate(path, 2*size+1) },
		"too long":          func(path string) error { return os.Truncate(path, 20*size) },
		"nothing in it":     func(path string) error { return os.Truncate(path, 0) },
		"gone":              os.Remove,
		"its first block damaged": func(path string) error {
			damageFile(t, path, 100)
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, before := filledTest(t)
			if err := tear(segmentPath(dir, 4)); err != nil {
				t.Fatal(err)
			}
			for round := range 2 {
				f := openTest(t, dir)
				stats := f.Stats()
				if round == 0 && stats.Last > before.Durable || stats.Last < before.Durable/2 || stats.DamagedBlocks+stats.MissingSegments > 0 {
					t.Errorf("before %+v, now %+v", before, stats)
				}
				if got := all(t, f); !slices.Equal(got, from(stats.Last, 1)) {
					t.Errorf("found %v, of %d", got, stats.Last)
				}
				appendTest(t, f, before.Last+100)
				if got := all(t, f); !slices.Equal(got, from(before.Last+100, 1)) {
					t.Errorf("found %v with the rows appended again", got)
				}
				if err := f.Close(); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

// Damage before the newest segment is reported, and costs only its own rows.
func TestDamagedSegments(t *testing.T) {
	t.Parallel()
	size := testOptions.BlockSize
	for name, test := range map[string]struct {
		damage          func(t *testing.T, dir string)
		blocks, missing int
		// atOpen is the number of blocks that Open finds.
		atOpen int
	}{
		"a block in the middle": {func(t *testing.T, dir string) { damageFile(t, segmentPath(dir, 2), size+100) }, 1, 0, 0},
		"a first block":         {func(t *testing.T, dir string) { damageFile(t, segmentPath(dir, 2), 5) }, 1, 0, 1},
		"a last block":          {func(t *testing.T, dir string) { damageFile(t, segmentPath(dir, 2), 3*size-1) }, 1, 0, 1},
		"a whole segment": {func(t *testing.T, dir string) {
			if err := os.WriteFile(segmentPath(dir, 2), []byte("what is this"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, 3, 0, 3},
		"the oldest segment": {func(t *testing.T, dir string) {
			if err := os.Truncate(segmentPath(dir, 1), 0); err != nil {
				t.Fatal(err)
			}
		}, 3, 0, 3},
		"a missing segment": {func(t *testing.T, dir string) {
			if err := os.Remove(segmentPath(dir, 2)); err != nil {
				t.Fatal(err)
			}
		}, 0, 1, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, before := filledTest(t)
			f := openTest(t, dir)
			good := map[int64]bool{}
			for _, id := range all(t, f) {
				good[id] = true
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			test.damage(t, dir)

			f = openTest(t, dir)
			stats := f.Stats()
			if stats.Last != before.Durable || stats.DamagedBlocks != test.atOpen || stats.MissingSegments != test.missing {
				t.Errorf("%+v; before %+v", stats, before)
			}
			appendTest(t, f, before.Last)
			got := all(t, f)
			// About 20 rows a block are gone, and no others.
			if gone := int(before.Last) - len(got); gone < 15*(test.blocks+3*test.missing) || gone > 30*(test.blocks+3*test.missing) {
				t.Errorf("%d of %d rows are gone", gone, before.Last)
			}
			// Pages find the same, wherever they begin.
			for i := range got {
				if page := ids(find(t, f, Query{Before: got[i], Limit: 7})); !slices.Equal(page, got[i+1:min(len(got), i+8)]) {
					t.Fatalf("the page before %d is %v", got[i], page)
				}
			}
			if stats := f.Stats(); stats.DamagedBlocks != test.blocks {
				t.Errorf("after the search %+v", stats)
			}
			// The damaged segment goes like the others.
			if err := f.DeleteBefore(before.Last + 1); err != nil {
				t.Fatal(err)
			}
			if stats := f.Stats(); stats.Segments != 1 || stats.DamagedBlocks != 0 || stats.MissingSegments != 0 {
				t.Errorf("with one segment left %+v", stats)
			}
		})
	}
}

func TestUnknownFormat(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"0000000005.headers.v2", "5.headers.v1", "x.headers.v1"} {
		dir, _ := filledTest(t)
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(dir, testOptions); !errors.Is(err, ErrFormat) || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestDeleteBefore(t *testing.T) {
	t.Parallel()
	dir, before := filledTest(t)
	f := openTest(t, dir)
	second := f.segments[1].first
	if err := f.DeleteBefore(second - 1); err != nil {
		t.Fatal(err)
	}
	if stats := f.Stats(); stats.Segments != 4 {
		t.Errorf("a segment with an article in it is deleted: %+v", stats)
	}
	if err := f.DeleteBefore(second); err != nil {
		t.Fatal(err)
	}
	if got := all(t, f); !slices.Equal(got, from(before.Durable, second)) {
		t.Errorf("found %v from %d on", got, second)
	}
	if stats := f.Stats(); stats.Segments != 3 || !stats.Oldest.Equal(testRow(second).Arrived) || stats.Rows != int(before.Durable-second+1) {
		t.Errorf("%+v", stats)
	}
	if err := f.DeleteBefore(math.MaxInt64); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	// The newest one stays, so the file still knows where to go on.
	f = openTest(t, dir)
	if stats := f.Stats(); stats.Segments != 1 || stats.Last != before.Durable || stats.MissingSegments != 0 {
		t.Errorf("%+v", stats)
	}
}

// Under its new name the file goes on: with new segments, and without the oldest.
func TestMove(t *testing.T) {
	t.Parallel()
	dir, before := filledTest(t)
	f := openTest(t, dir)
	moved := dir + ".moved"
	if err := f.Move(moved); err != nil {
		t.Fatal(err)
	}
	last := 2 * before.Durable
	appendTest(t, f, last)
	second := f.segments[1].first
	if err := f.DeleteBefore(second); err != nil {
		t.Fatal(err)
	}
	if err := f.Sync(); err != nil {
		t.Fatal(err)
	}
	if got := all(t, f); !slices.Equal(got, from(last, second)) {
		t.Errorf("found %v from %d on", got, second)
	}
	if err := f.Move(filepath.Join(dir, "missing", "headers")); err == nil {
		t.Error("the file moved to a directory that is not there")
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Move(dir); !errors.Is(err, ErrClosed) {
		t.Errorf("a closed file moves: %v", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the old directory: %v", err)
	}
	f = openTest(t, moved)
	if stats := f.Stats(); stats.Last < before.Durable || stats.Segments < 3 || stats.MissingSegments != 0 {
		t.Errorf("%+v", stats)
	}
}

func TestSearchRefusesEmptyWords(t *testing.T) {
	t.Parallel()
	f := openTest(t, t.TempDir())
	for _, word := range []string{"", " \t", "\u0301", "\u200b"} {
		for _, q := range []Query{{Subject: []string{"a", word}}, {Author: []string{word}}} {
			if _, err := f.Search(t.Context(), q); !errors.Is(err, ErrEmptyWord) {
				t.Errorf("%+q: %v", append(q.Subject, q.Author...), err)
			}
		}
	}
}

func TestSearchAsksOnceForAGroup(t *testing.T) {
	t.Parallel()
	dir, _ := filledTest(t)
	f := openTest(t, dir)
	asked := 0
	refuse := func(name []byte) bool { asked++; return string(name) != "de.test" }
	if hits := find(t, f, Query{Group: refuse, Limit: 5}); len(hits) > 0 || asked != 1 {
		t.Errorf("%d hits, asked %d times", len(hits), asked)
	}
}

func TestSearchEndsWithItsContext(t *testing.T) {
	t.Parallel()
	dir, _ := filledTest(t)
	f := openTest(t, dir)
	ctx, cancel := context.WithCancel(t.Context())
	// The search ends while it runs.
	_, err := f.Search(ctx, Query{Limit: 5, Group: func([]byte) bool { cancel(); return false }})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Search: %v", err)
	}
	if _, err := f.Thread(ctx, []string{testID(1)}, 5); !errors.Is(err, context.Canceled) {
		t.Errorf("Thread: %v", err)
	}
}

// A search for days ends at rows that arrived two days before the first one, and
// not earlier: a date can run ahead that far.
func TestSearchStopsAtTheOldestDay(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	f := openTest(t, dir)
	const early = 60
	for id := int64(1); id <= 400; id++ {
		row := testRow(id) // An hour after the one before.
		if id == early {
			row.Posted = row.Arrived.Add(datesAhead)
		}
		if err := f.Append(row); err != nil {
			t.Fatal(err)
		}
	}
	day := testRow(early).Arrived.Add(datesAhead)
	if got := ids(find(t, f, Query{From: day, Limit: 1000})); !slices.Equal(got, append(from(400, early+48), early)) {
		t.Errorf("found %v", got)
	}
	// Damage in the oldest block shows whether it was read.
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	f = openTest(t, dir)
	damageFile(t, segmentPath(dir, 1), 100)
	find(t, f, Query{From: testRow(300).Arrived, Limit: 1000})
	if stats := f.Stats(); stats.DamagedBlocks != 0 {
		t.Error("the search went on to the oldest block")
	}
}

// Random searches, pages and threads find what a loop over the rows finds, also
// after the file was closed and segments were deleted.
func TestSearchLikeAModel(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(2, 2))
	words := []string{"a", "ab", "b a", "Übung", "x", "helm"}
	text := func() string {
		var out []string
		for range random.IntN(4) {
			out = append(out, words[random.IntN(len(words))])
		}
		return strings.Join(out, " ")
	}
	groups := []string{"a", "a.b", "b", "c"}
	dir := t.TempDir()
	f := openTest(t, dir)
	rows := []Row{{}} // The row with ID n is the nth.
	first := int64(1)
	fill := func(to int) {
		for f.Stats().Last+1 < int64(to) {
			id := f.Stats().Last + 1
			if id == int64(len(rows)) {
				row := testRow(id)
				row.Subject, row.Name, row.Address = text(), text(), text()
				row.Posted = row.Arrived.Add(time.Duration(random.IntN(100)-52) * time.Hour)
				row.Groups = nil
				for _, g := range random.Perm(4)[:random.IntN(3)] {
					row.Groups = append(row.Groups, Group{groups[g], id})
				}
				if id > 1 && random.IntN(4) > 0 {
					row.Parent = testID(max(id-1-random.Int64N(60), 1))
				}
				rows = append(rows, row)
			}
			if err := f.Append(rows[id]); err != nil {
				t.Fatal(err)
			}
		}
	}
	for round := range 300 {
		fill(len(rows) + random.IntN(8))
		switch round % 50 {
		case 20:
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			f = openTest(t, dir)
			fill(len(rows))
		case 40:
			if err := f.DeleteBefore(int64(len(rows) / 2)); err != nil {
				t.Fatal(err)
			}
			if f.segments[0].number > 1 {
				first = f.segments[0].first
			}
		}

		q := Query{Limit: 1 + random.IntN(30)}
		for range random.IntN(3) {
			q.Subject = append(q.Subject, words[random.IntN(len(words))])
		}
		for range random.IntN(2) {
			q.Author = append(q.Author, words[random.IntN(len(words))])
		}
		group := ""
		if random.IntN(3) == 0 {
			group = groups[random.IntN(len(groups))]
			q.Group = func(name []byte) bool { return string(name) == group }
		}
		if random.IntN(3) == 0 {
			q.From = testRow(random.Int64N(int64(len(rows)))).Arrived
		}
		if random.IntN(3) == 0 {
			q.To = testRow(random.Int64N(int64(len(rows)))).Arrived
		}
		switch random.IntN(8) {
		case 0:
			q.Parent = testID(random.Int64N(int64(len(rows))))
		case 1:
			q.MessageID = testID(random.Int64N(int64(len(rows))))
		}
		var want []Hit
		for _, row := range slices.Backward(rows[first:]) {
			if matches(row, q, group) {
				hit := Hit{ID: row.ID, Message: HashOf(row.MessageID), Arrived: row.Arrived, Posted: row.Posted, Groups: row.Groups}
				if row.Parent != "" {
					hit.Parent = HashOf(row.Parent)
				}
				want = append(want, hit)
			}
		}
		var got []Hit
		for page := q; ; page.Before = got[len(got)-1].ID {
			hits := find(t, f, page)
			got = append(got, hits...)
			if len(hits) < q.Limit {
				break
			}
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("round %d: %+v in %q found\n%v; want\n%v", round, q, group, got, want)
		}

		// A thread, and some names that are not here.
		thread := map[string]bool{testID(0): true, testID(1 << 40): true, testID(random.Int64N(int64(len(rows)))): true}
		var named []string
		for id := range thread {
			named = append(named, id)
		}
		var below []int64
		for _, row := range rows[first:] {
			if thread[row.MessageID] || row.Parent != "" && thread[row.Parent] {
				thread[row.MessageID] = true
				below = append(below, row.ID)
			}
		}
		limit := 1 + random.IntN(200)
		hits, err := f.Thread(t.Context(), named, limit)
		if err != nil || !slices.Equal(ids(hits), below[:min(limit, len(below))]) {
			t.Fatalf("round %d: the thread of %v is %v, %v; want %v", round, named, ids(hits), err, below)
		}
	}
	if first == 1 || len(rows) < 500 {
		t.Errorf("%d rows, the first is %d", len(rows), first)
	}
}

// Pages neither skip nor repeat a row while others are appended and segments are
// deleted.
func TestSearchWhileRowsComeAndGo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	f := openTest(t, dir)
	const last = 6000
	var deleted atomic.Int64 // All rows from this one on are there.
	var done atomic.Bool
	var wait sync.WaitGroup
	wait.Go(func() {
		defer done.Store(true)
		for id := int64(1); id <= last; id++ {
			if err := f.Append(testRow(id)); err != nil {
				t.Error(err)
				return
			}
			if id%100 == 0 {
				deleted.Store(max(id-1000, 0))
				if err := errors.Join(f.Sync(), f.DeleteBefore(id-1000)); err != nil {
					t.Error(err)
				}
			}
		}
	})
	var pages atomic.Int64
	for range 3 {
		wait.Go(func() {
			for !done.Load() {
				q := Query{Subject: []string{"subject"}, Limit: 37}
				for {
					hits, err := f.Search(t.Context(), q)
					if err != nil {
						t.Error(err)
						return
					}
					pages.Add(1)
					for _, hit := range hits {
						if q.Before != 0 && hit.ID != q.Before-1 {
							t.Errorf("%d follows %d", hit.ID, q.Before)
							return
						}
						q.Before = hit.ID
					}
					if len(hits) < q.Limit {
						break
					}
				}
				if q.Before > max(deleted.Load(), 1) {
					t.Errorf("the pages end at %d, but rows from %d on are there", q.Before, deleted.Load())
				}
				if _, err := f.Thread(t.Context(), []string{testID(q.Before)}, 10); err != nil {
					t.Error(err)
				}
				f.Stats()
			}
		})
	}
	wait.Wait()
	stats := f.Stats()
	if stats.Rows > 1200 || stats.Rows < 1000 || stats.Last != last || stats.DamagedBlocks != 0 {
		t.Errorf("%+v", stats)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	for _, s := range f.segments {
		if s.users != 0 {
			t.Errorf("segment %d has %d users", s.number, s.users)
		}
	}
	t.Logf("%d pages", pages.Load())
}

// A search that runs goes on with a segment that is deleted, and with a file
// that is closed.
func TestSearchKeepsItsSegments(t *testing.T) {
	t.Parallel()
	dir, before := filledTest(t)
	f := openTest(t, dir)
	var once sync.Once
	hits := find(t, f, Query{Limit: math.MaxInt, Group: func([]byte) bool {
		once.Do(func() {
			if err := errors.Join(f.DeleteBefore(math.MaxInt64), f.Close()); err != nil {
				t.Error(err)
			}
		})
		return true
	}})
	if !slices.Equal(ids(hits), from(before.Durable, 1)) {
		t.Errorf("found %v", ids(hits))
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Errorf("%d files, %v", len(files), err)
	}
}
