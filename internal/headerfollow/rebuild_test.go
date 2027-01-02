package headerfollow

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/headerfile"
)

const (
	tookOver = "the new header file is complete and replaces the old one"
	givenUp  = "the new header file is given up"
	notNow   = "the header file cannot be made again now"
)

// rebuilding starts a site with articles and a rebuild that has done some of
// its work and has far to go: a page takes half a second.
func rebuilding(t *testing.T, s *site) *Follower {
	t.Helper()
	s.file.SegmentBlocks = 40 // Each full segment is synced, which takes the most time.
	s.add(7 * pageSize)
	f := s.start(t)
	s.change(func() { s.slow = time.Millisecond })
	if err := f.Rebuild(); err != nil {
		t.Fatal(err)
	}
	pass(1200 * time.Millisecond)
	halfway(t, f)
	return f
}

func halfway(t *testing.T, f *Follower) Stats {
	t.Helper()
	stats := expectState(t, f, Following, "")
	if r := stats.Rebuild; r == nil || r.Rows < pageSize || r.Rows >= 6*pageSize || r.Behind < pageSize || r.Bytes == 0 || r.Began.IsZero() {
		t.Fatalf("the rebuild is at %+v", r)
	}
	return stats
}

// alone checks that there is only the one file on the disk.
func (s *site) alone(t *testing.T) {
	t.Helper()
	files, err := os.ReadDir(filepath.Dir(s.dir))
	if err != nil || len(files) != 1 || files[0].Name() != Dirname {
		t.Errorf("on the disk are %v, %v; want only %s", files, err, Dirname)
	}
}

func TestTheOldFileStaysInUseDuringARebuild(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		f := rebuilding(t, s)
		count := s.last
		has(t, f, from(1, count)...)
		if stats := halfway(t, f); stats.File.Rows != int(count) || !stats.Complete || !f.Complete() || stats.Behind != 0 || stats.Lag != 0 {
			t.Fatalf("beside the rebuild the numbers are %+v", stats)
		}

		// New articles come before the next page of the rebuild.
		s.add(10)
		pass(700 * time.Millisecond)
		has(t, f, from(1, count+10)...)
		halfway(t, f)

		// A second one changes nothing.
		first := halfway(t, f).Rebuild
		if err := f.Rebuild(); err != nil {
			t.Fatal(err)
		}
		pass(600 * time.Millisecond) // The page that was begun takes that long.
		if second := halfway(t, f).Rebuild; second.Began != first.Began || second.Rows < first.Rows {
			t.Fatalf("a second rebuild makes %+v of %+v", second, first)
		}
		pass(time.Minute)
		has(t, f, from(1, count+10)...)
		if stats := expectState(t, f, Following, ""); stats.Rebuild != nil || !stats.Complete || stats.File.Rows != int(count)+10 {
			t.Fatalf("after the rebuild the numbers are %+v", stats)
		}
		s.logged(t, tookOver, 1)
		s.logged(t, "level=WARN", 0)
		s.alone(t)

		// It goes on in its new place, with new segments and the next start.
		s.add(100)
		pass(time.Minute)
		f.Stop()
		f = s.start(t)
		pass(time.Minute)
		has(t, f, from(1, count+110)...)
		s.logged(t, fmt.Sprintf("added=%d", count+110), 0)
	})
}

func TestTheRebuildWaitsWhileTheFileInUseIsBehind(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		f := rebuilding(t, s)
		s.add(8 * pageSize)
		pass(time.Second) // For the page that was begun, and the look at the new ones.
		before := halfway(t, f)
		pass(2 * time.Second) // A page and the longest rest.
		if after := halfway(t, f); after.File.Rows <= before.File.Rows || after.Rebuild.Rows != before.Rebuild.Rows {
			t.Fatalf("the file in use went from %d rows to %d, and the new one from %d to %d",
				before.File.Rows, after.File.Rows, before.Rebuild.Rows, after.Rebuild.Rows)
		}
		pass(time.Minute)
		has(t, f, from(1, s.last)...)
		s.logged(t, tookOver, 1)
	})
}

// If the new file of a damaged one is given up, gonn does not begin the next at once.
func TestItWaitsAfterItGaveUp(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.add(4 * pageSize)
		f := s.start(t)
		s.change(func() { s.slow = time.Millisecond })
		damage(t, s)
		if _, err := f.Search(t.Context(), headerfile.Query{Subject: []string{"article"}, Limit: 1 << 20}); err != nil {
			t.Fatal(err)
		}
		pass(lookEvery + 700*time.Millisecond)
		s.change(func() { s.low = "low free space" })
		pass(time.Second)
		s.change(func() { s.low = "" })
		pass(retryEvery / 2)
		const again = "is damaged and is made again"
		s.logged(t, givenUp, 1)
		s.logged(t, again, 1)
		pass(retryEvery)
		s.logged(t, again, 2)
		s.logged(t, tookOver, 1)
		has(t, f, from(1, s.last)...)
	})
}

// The first file has nothing beside it, and is new anyway.
func TestARebuildOfAFileThatIsBeingMade(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.add(3 * pageSize)
		s.slow = time.Millisecond
		f := s.start(t)
		pass(700 * time.Millisecond)
		if stats := expectState(t, f, Rebuilding, ""); stats.Rebuild != nil || stats.Complete {
			t.Fatalf("the first file has the numbers %+v", stats)
		}
		if err := f.Rebuild(); err != nil {
			t.Fatal(err)
		}
		pass(time.Minute)
		has(t, f, from(1, s.last)...)
		s.logged(t, "is being made again already", 1)
		s.logged(t, tookOver, 0)

		// One that only goes on after a start is completed first.
		f.Stop()
		s.add(2 * pageSize)
		f = s.start(t)
		if err := f.Rebuild(); err != nil {
			t.Fatal(err)
		}
		pass(time.Minute)
		has(t, f, from(1, s.last)...)
		s.logged(t, tookOver, 1)
	})
}

// Searches run all the time while articles arrive and the file is made again and
// again. None fails, and none misses an article that is older than two looks.
func TestSearchesDuringRebuilds(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.add(300)
		f := s.start(t)
		pass(2 * lookEvery) // Until the articles are old enough.
		s.change(func() { s.slow = time.Millisecond })

		end := make(chan struct{})
		var searches sync.WaitGroup
		for worker := range 4 {
			searches.Go(func() {
				for n := 0; ; n++ {
					select {
					case <-end:
						return
					case <-time.After(time.Duration(worker+1) * 7 * time.Millisecond):
					}
					var old int64
					s.change(func() {
						for old = s.last; old > 0 && time.Since(s.filed[old]) < 2*lookEvery; old-- {
						}
					})
					if !f.Complete() {
						t.Error("the file is not complete")
						return
					}
					if worker == 0 {
						hits, err := f.Thread(t.Context(), []string{"<1@example.net>", fmt.Sprintf("<%d@example.net>", old)}, 10)
						if err != nil || len(hits) != 2 {
							t.Errorf("thread lookup %d found %d articles, %v", n, len(hits), err)
							return
						}
						continue
					}
					hits, err := f.Search(t.Context(), headerfile.Query{Subject: []string{"article"}, Limit: 1 << 20})
					if err != nil || int64(len(hits)) < old || hits[len(hits)-1].ID != 1 || hits[0].ID != int64(len(hits)) {
						t.Errorf("search %d found %d articles of %d, %v", n, len(hits), old, err)
						return
					}
				}
			})
		}
		for range 6 {
			if err := f.Rebuild(); err != nil {
				t.Fatal(err)
			}
			for range 25 {
				s.add(3)
				pass(50 * time.Millisecond)
			}
		}
		close(end)
		searches.Wait()
		stats := expectState(t, f, Following, "")
		if stats.Searches.Failed+stats.Threads.Failed+stats.Searches.Aborted+stats.Threads.Aborted != 0 {
			t.Errorf("the questions are %+v and %+v", stats.Searches, stats.Threads)
		}
		if got := strings.Count(s.log.String(), tookOver); got < 4 {
			t.Errorf("the file was replaced only %d times", got)
		}
	})
}

// A search that has the old file when it is closed is asked again of the new one.
func TestASearchThatMeetsTheChange(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.add(100)
		f := s.start(t)
		change := func() {
			if err := f.Rebuild(); err != nil {
				t.Fatal(err)
			}
			pass(lookEvery)
		}
		calls := 0
		ask := func() ([]headerfile.Hit, error) {
			calls = 0
			return f.ask(t.Context(), &f.searches, func(file *headerfile.File) ([]headerfile.Hit, error) {
				if calls++; calls == 1 {
					change()
				}
				return file.Search(t.Context(), headerfile.Query{Subject: []string{"article"}, Limit: 1000})
			})
		}
		if hits, err := ask(); err != nil || len(hits) != 100 || calls != 2 {
			t.Fatalf("%d articles, %v, in %d calls", len(hits), err, calls)
		}
		change = func() { f.SetEnabled(false); synctest.Wait() }
		if _, err := ask(); !errors.Is(err, ErrOff) || calls != 1 {
			t.Fatalf("switched off meanwhile: %v, in %d calls", err, calls)
		}
	})
}

// The disk is copied after every rename, and gonn starts from each copy, as it
// would after a crash there.
func TestACrashDuringTheChange(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		var copies []string
		root := t.TempDir()
		keep := func() {
			to := filepath.Join(root, fmt.Sprint(len(copies)))
			if err := os.CopyFS(to, os.DirFS(filepath.Dir(s.dir))); err != nil {
				t.Error(err)
			}
			copies = append(copies, to)
		}
		s.moved = keep
		f := rebuilding(t, s)
		s.change(keep) // In the middle of the work.
		pass(time.Minute)
		s.logged(t, tookOver, 1)
		f.Stop()

		var seen []string
		for _, dir := range copies {
			var names []string
			files, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			for _, file := range files {
				names = append(names, file.Name())
			}
			seen = append(seen, strings.Join(names, " "))

			after := newSite(t)
			after.dir, after.file = filepath.Join(dir, Dirname), s.file
			after.add(int(s.last))
			f := after.start(t)
			has(t, f, from(1, s.last)...)
			after.alone(t)
			// It went on with a whole file, and lacked only what was in memory.
			after.logged(t, fmt.Sprintf("added=%d ", s.last), 0)
			after.logged(t, "the header file is complete", 1)
			after.logged(t, "level=WARN", 0)
			f.Stop()
		}
		want := []string{"headers headers.new", "headers.new headers.old", "headers headers.old", "headers headers.removing"}
		if !slices.Equal(seen, want) {
			t.Errorf("the copies have %q; want %q", seen, want)
		}
	})
}

// A new file alone may be half made, for instance if somebody deleted the other.
func TestItNeverTakesAHalfMadeFile(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		f := rebuilding(t, s)
		f.Stop()
		if err := os.RemoveAll(s.dir); err != nil {
			t.Fatal(err)
		}
		s.change(func() { s.slow = 0 })
		f = s.start(t)
		has(t, f, from(1, s.last)...)
		s.logged(t, fmt.Sprintf("added=%d ", s.last), 2)
		s.alone(t)
	})
}

func TestItGivesUpTheNewFile(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		state    State
		happens  func(s *site)
		reason   string
		goesOver func(s *site)
	}{
		"low space": {Paused, func(s *site) { s.low = "low free space" }, "low free space", func(s *site) { s.low = "" }},
		// Before gonn takes no more articles.
		"less room": {Following, func(s *site) { s.room = func() (int64, error) { return margin - 1, nil } }, "no room for a second", func(s *site) { s.room = nil }},
		"a full disk": {Following, func(s *site) {
			s.file.WriteAt = func(*os.File, []byte, int64) (int, error) { return 0, syscall.ENOSPC }
		}, "no space left", func(s *site) { s.file.WriteAt = nil }},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := newSite(t)
				var room func() (int64, error)
				s.room = func() (int64, error) {
					s.mu.Lock()
					defer s.mu.Unlock()
					if room == nil {
						return 1 << 40, nil
					}
					return room()
				}
				var writeAt func(*os.File, []byte, int64) (int, error)
				s.file.WriteAt = func(file *os.File, data []byte, at int64) (int, error) {
					s.mu.Lock()
					defer s.mu.Unlock()
					if writeAt == nil {
						return file.WriteAt(data, at)
					}
					return writeAt(file, data, at)
				}
				f := rebuilding(t, s)
				apply := func(change func(*site)) {
					s.change(func() {
						faked := site{low: s.low}
						change(&faked)
						s.low, room, writeAt = faked.low, faked.room, faked.file.WriteAt
					})
				}
				apply(test.happens)
				pass(2 * time.Second)
				reason := ""
				if test.state == Paused {
					reason = test.reason
				}
				if stats := expectState(t, f, test.state, reason); stats.Rebuild != nil || !stats.Complete {
					t.Fatalf("the numbers are %+v", stats)
				}
				has(t, f, from(1, s.last)...)
				s.alone(t)
				s.logged(t, givenUp, 1)
				if !strings.Contains(s.log.String(), test.reason) {
					t.Errorf("the log lacks %q", test.reason)
				}
				apply(test.goesOver)
				pass(2 * time.Second)
				if err := f.Rebuild(); err != nil {
					t.Fatal(err)
				}
				pass(time.Minute)
				has(t, f, from(1, s.last)...)
				s.logged(t, tookOver, 1)
			})
		})
	}
}

func TestSwitchingOffOrStoppingEndsARebuild(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		f := rebuilding(t, s)
		f.SetEnabled(false)
		pass(2 * time.Second)
		if stats := expectState(t, f, Off, ""); stats.Rebuild != nil || stats.Complete {
			t.Fatalf("switched off, the numbers are %+v", stats)
		}
		if files, err := os.ReadDir(filepath.Dir(s.dir)); err != nil || len(files) != 0 {
			t.Fatalf("switched off, there are still %v, %v", files, err)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		f := rebuilding(t, s)
		f.Stop()
		f = s.start(t)
		pass(time.Minute)
		has(t, f, from(1, s.last)...)
		s.logged(t, tookOver, 0)
		s.logged(t, fmt.Sprintf("added=%d ", s.last), 1)
		s.alone(t)
	})
}

// Without room for two files, the old one stays: unless it is made again to be
// smaller, which is what makes room.
func TestWithoutRoomForTwoFiles(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		var mu sync.Mutex
		room := int64(margin)
		s.room = func() (int64, error) {
			mu.Lock()
			defer mu.Unlock()
			return room, nil
		}
		s.add(400)
		f := s.start(t)
		if err := f.Rebuild(); !errors.Is(err, ErrNoRoom) {
			t.Fatalf("a rebuild without room: %v", err)
		}
		s.logged(t, "made again", 0)

		// Damage waits, with what is left.
		damage(t, s)
		find := func() int {
			hits, err := f.Search(t.Context(), headerfile.Query{Subject: []string{"article"}, Limit: 1000})
			if err != nil {
				t.Fatal(err)
			}
			return len(hits)
		}
		find()
		pass(retryEvery / 2)
		if found := find(); found < 300 || found == 400 || !f.Complete() {
			t.Fatalf("%d articles are found in the damaged file", found)
		}
		s.logged(t, notNow, 1)
		mu.Lock()
		room = 2 * margin
		mu.Unlock()
		pass(retryEvery)
		has(t, f, from(1, 400)...)
		s.logged(t, tookOver, 1)

		mu.Lock()
		room = margin // For one file, and not for two.
		mu.Unlock()
		s.overwrite(2, 400)
		pass(tendEvery + lookEvery)
		has(t, f, 1)
		s.logged(t, "deleted first for lack of room", 1)
		s.logged(t, tookOver, 1)
	})
}

// A file that gonn cannot use, and may not repair again today, is no obstacle for
// the operator.
func TestARebuildOfAFileThatCannotBeUsed(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.add(100)
		f := s.start(t)
		for range 2 {
			if err := os.RemoveAll(s.dir); err != nil {
				t.Fatal(err)
			}
			pass(tendEvery + lookEvery)
		}
		if state, _ := f.State(); state != Failed {
			t.Fatalf("without its directory the state is %v", state)
		}
		has(t, f, from(1, 100)...)
		if err := f.Rebuild(); err != nil {
			t.Fatal(err)
		}
		pass(lookEvery)
		has(t, f, from(1, 100)...)
		expectState(t, f, Following, "")
		if _, err := os.Stat(s.dir); errors.Is(err, fs.ErrNotExist) {
			t.Fatal("there is no file")
		}
	})
}
