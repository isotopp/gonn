package headerfollow

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/headerfile"
)

// fault is an error that a test switches on and off.
type fault struct {
	mu  sync.Mutex
	err error
}

func (f *fault) set(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fault) get() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

// breakable lets writes fail to segments that were opened in the directory of the
// file, and not in that of a new one.
func (s *site) breakable() *fault {
	broken := &fault{}
	s.file.WriteAt = func(file *os.File, data []byte, at int64) (int, error) {
		if err := broken.get(); err != nil && filepath.Dir(file.Name()) == s.dir {
			return 0, err
		}
		return file.WriteAt(data, at)
	}
	return broken
}

// The disk refuses each write to the old file, and will go on so. A rebuild is what
// the operator can do about it.
func TestARebuildRescuesAFileWithALastingError(t *testing.T) {
	t.Parallel()
	for _, lasting := range []error{syscall.EIO, syscall.EACCES} {
		t.Run(lasting.Error(), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s := newSite(t)
				broken := s.breakable()
				s.add(400)
				f := s.start(t)
				broken.set(lasting)
				s.add(100)
				pass(time.Minute)
				if state, _ := f.State(); state != Failed || f.Complete() {
					t.Fatalf("the state is %v", state)
				}
				if err := f.Rebuild(); err != nil {
					t.Fatal(err)
				}
				pass(2 * lookEvery)
				has(t, f, from(1, 500)...)
				expectState(t, f, Following, "")
				if !f.Complete() {
					t.Error("the new file is not complete")
				}
				s.alone(t)
			})
		})
	}
}

// The same for a file that was not complete yet, which no search uses.
func TestARebuildRescuesAnUnfinishedFile(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.add(400)
		s.start(t).Stop()
		// Only this file is broken: the mark goes with its directory.
		mark := filepath.Join(s.dir, "broken")
		if err := os.WriteFile(mark, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		s.file.WriteAt = func(file *os.File, data []byte, at int64) (int, error) {
			if _, err := os.Stat(mark); err == nil {
				return 0, syscall.EIO
			}
			return file.WriteAt(data, at)
		}
		s.add(100)
		f := s.start(t)
		pass(time.Minute)
		if state, _ := f.State(); state != Failed {
			t.Fatalf("the state is %v", state)
		}
		if err := f.Rebuild(); err != nil {
			t.Fatal(err)
		}
		pass(lookEvery)
		has(t, f, from(1, 500)...)
		s.logged(t, "made again, as asked", 1)
	})
}

// One old segment cannot be deleted. The rest goes on.
func TestHousekeepingThatFailsDoesNotStopFollowing(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.add(400)
		f := s.start(t)
		pass(lookEvery)
		segments := expectState(t, f, Following, "").File.Segments
		names, err := filepath.Glob(filepath.Join(s.dir, "*.headers.*"))
		if err != nil || len(names) < 5 {
			t.Fatalf("the segments are %v, %v", names, err)
		}
		// A directory with something in it cannot be removed.
		if err := os.Remove(names[0]); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(names[0], "in the way"), 0o700); err != nil {
			t.Fatal(err)
		}
		s.change(func() { s.oldest = 300 })
		for range 10 {
			s.add(10)
			pass(time.Minute)
			expectState(t, f, Following, "")
			if hits, err := f.Search(t.Context(), headerfile.Query{Subject: []string{"article"}, Limit: 1}); err != nil || len(hits) != 1 || hits[0].ID != s.last || !f.Complete() {
				t.Fatalf("the newest article is %+v, %v, and the file is complete: %v", hits, err, f.Complete())
			}
		}
		s.logged(t, "level=WARN", 1)
		if err := os.RemoveAll(names[0]); err != nil {
			t.Fatal(err)
		}
		pass(tendEvery + lookEvery)
		if left := expectState(t, f, Following, "").File.Segments; left >= segments/2+3 {
			t.Errorf("%d of %d segments are left", left, segments)
		}
	})
}

func TestTheNewFileStaysInUseIfTheOldOneCannotBeDeleted(t *testing.T) {
	t.Parallel()
	for name, hook := range map[string]func(*site, *fault){
		"delete": func(s *site, broken *fault) {
			s.removeAll = func(path string) error {
				if _, err := os.Lstat(path); err == nil && broken.get() != nil && strings.HasSuffix(path, removing) {
					return broken.get()
				}
				return os.RemoveAll(path)
			}
		},
		"sync": func(s *site, broken *fault) {
			s.syncDirectory = func(string) error { return broken.get() }
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s := newSite(t)
				var broken fault
				hook(s, &broken)
				s.add(400)
				f := s.start(t)
				broken.set(syscall.EIO)
				if err := f.Rebuild(); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				for range 5 {
					expectState(t, f, Following, "")
					if !f.Complete() {
						t.Fatal("the new file is not complete")
					}
					s.add(1)
					pass(time.Minute)
					has(t, f, from(1, s.last)...)
				}
				s.logged(t, tookOver, 1)
				s.logged(t, "level=WARN", 1)

				// Nor does what is left stop the next start.
				f.Stop()
				f = s.start(t)
				has(t, f, from(1, s.last)...)
				if !f.Complete() {
					t.Fatal("after a start the file is not complete")
				}
				broken.set(nil)
				pass(tendEvery + lookEvery)
				s.alone(t)
				expectState(t, f, Following, "")
			})
		})
	}
}

func TestAnUnknownFormatIsNoDamage(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.add(400)
		for n := range 3 { // Also three times a day.
			s.change(func() { s.slow = 0 })
			f := s.start(t)
			has(t, f, from(1, 400)...)
			f.Stop()
			names, err := filepath.Glob(filepath.Join(s.dir, "*.headers.*"))
			if err != nil || len(names) == 0 {
				t.Fatalf("the segments are %v, %v", names, err)
			}
			if err := os.Rename(names[0], strings.TrimSuffix(names[0], "v1")+"v9"); err != nil {
				t.Fatal(err)
			}
			s.change(func() { s.slow = time.Millisecond })
			f = s.start(t)
			pass(100 * time.Millisecond)
			expectState(t, f, Rebuilding, "another version of gonn")
			pass(time.Minute)
			has(t, f, from(1, 400)...)
			expectState(t, f, Following, "")
			f.Stop()
			s.logged(t, "from another version of gonn and is made again", n+1)
		}
		s.logged(t, "damaged", 0)
		if _, err := os.Stat(filepath.Join(s.dir, repairedFile)); err == nil {
			t.Error("it counts as the repair of the day")
		}
	})
}

// unreadable makes articles unreadable, and returns what makes them readable again.
func (s *site) unreadable(ids ...int64) (recover func()) {
	texts := map[int64]string{}
	s.change(func() {
		for _, id := range ids {
			texts[id], s.texts[id] = s.texts[id], "unreadable"
		}
	})
	return func() {
		s.change(func() {
			for id, text := range texts {
				s.texts[id] = text
			}
		})
	}
}

func TestADiskThatRecoversCostsNoRow(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.add(100)
		f := s.start(t)
		s.add(10)
		recovered := s.unreadable(103, 105)
		pass(30 * time.Second)
		has(t, f, from(1, 102)...)
		recovered()
		pass(30 * time.Second)
		has(t, f, from(1, 110)...)
		if stats := expectState(t, f, Following, ""); !stats.Complete {
			t.Fatalf("the numbers are %+v", stats)
		}
	})
}

// Part of the disk is gone. The file waits a minute for it and not for each article,
// and goes on. The count stays with the file.
func TestArticlesThatStayUnreadableAreCounted(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.add(100)
		f := s.start(t)
		s.add(4 * pageSize)
		s.unreadable(from(200, 1799)...)
		pass(patience / 2)
		if stats := expectState(t, f, Following, ""); stats.Unreadable != 0 || stats.Behind == 0 || !stats.Complete {
			t.Fatalf("while it waits the numbers are %+v", stats)
		}
		pass(patience)
		want := append(from(1, 199), from(1800, s.last)...)
		has(t, f, want...)
		if stats := expectState(t, f, Following, ""); stats.Unreadable != 1600 || stats.Behind != 0 {
			t.Fatalf("the numbers are %+v", stats)
		}

		// Whoever comes later is waited for again.
		s.add(10)
		s.unreadable(s.last - 5)
		pass(patience / 2)
		has(t, f, append(want, from(2101, 2104)...)...)
		pass(patience)
		if stats := expectState(t, f, Following, ""); stats.Unreadable != 1601 {
			t.Fatalf("the numbers are %+v", stats)
		}

		// A start reads the last articles again, and counts none twice.
		f.Stop()
		f = s.start(t)
		pass(2 * patience)
		if stats := expectState(t, f, Following, ""); stats.Unreadable != 1601 {
			t.Fatalf("after a start the numbers are %+v", stats)
		}

		// A rebuild that is no worse takes the place of the file.
		if err := f.Rebuild(); err != nil {
			t.Fatal(err)
		}
		pass(3 * patience)
		s.logged(t, tookOver, 1)
		if stats := expectState(t, f, Following, ""); stats.Unreadable != 1601 {
			t.Fatalf("after a rebuild the numbers are %+v", stats)
		}
	})
}

// The new file is slow, and the old one fails all the while. It loses its directory
// too. The new one lacks an article, but the old one is no longer complete.
func TestARebuildGoesOnWhateverTheOldFileDoes(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		broken := s.breakable()
		f := rebuilding(t, s)
		broken.set(syscall.EIO)
		s.unreadable(s.last - 10)
		s.add(100)
		pass(2 * time.Second)
		if state, _ := f.State(); state != Failed || f.Complete() {
			t.Fatalf("the state is %v", state)
		}
		if stats, err := f.Stats(t.Context()); err != nil || stats.Rebuild == nil {
			t.Fatalf("the numbers are %+v, %v", stats, err)
		}
		if err := os.RemoveAll(s.dir); err != nil {
			t.Fatal(err)
		}
		pass(5 * time.Minute)
		stats := expectState(t, f, Following, "")
		if !stats.Complete || stats.Unreadable != 1 || stats.File.Rows != int(s.last)-1 {
			t.Fatalf("the numbers are %+v", stats)
		}
		s.logged(t, tookOver, 1)
		s.logged(t, givenUp, 0)
		s.alone(t)
	})
}

func TestARebuildLeavesOutNoMoreThanTheOldFile(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.add(100)
		f := s.start(t)
		recovered := s.unreadable(50)
		if err := f.Rebuild(); err != nil {
			t.Fatal(err)
		}
		pass(5 * time.Minute)
		has(t, f, from(1, 100)...)
		s.logged(t, tookOver, 0)
		s.logged(t, givenUp, 1)
		s.logged(t, "it lacks 1 articles that cannot be read, and the old one lacks 0", 1)
		s.alone(t)
		recovered()
		if err := f.Rebuild(); err != nil {
			t.Fatal(err)
		}
		pass(lookEvery)
		s.logged(t, tookOver, 1)
	})
}
