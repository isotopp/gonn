package headerfollow

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

const givenBack = "an unfinished header file is deleted for lack of room"

// disk is a disk of which the header file takes a part.
type disk struct {
	mu     sync.Mutex
	dir    string
	free   int64 // without a header file
	lowest int64 // that Room returned
}

func newDisk(s *site, free int64) *disk {
	d := &disk{dir: filepath.Dir(s.dir), free: free, lowest: free}
	s.room = d.room
	return d
}

func (d *disk) used() (used int64) {
	_ = filepath.WalkDir(d.dir, func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			if info, err := entry.Info(); err == nil {
				used += info.Size()
			}
		}
		return nil
	})
	return used
}

func (d *disk) room() (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	room := d.free - d.used()
	d.lowest = min(d.lowest, room)
	return room, nil
}

func (d *disk) set(free int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.free = free
}

func TestTheFirstFileNeedsRoom(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.file.SegmentBlocks = 1000
		s.add(20_000) // For 4 MB, and as much again to leave free.
		d := newDisk(s, 7_000_000)
		f := s.start(t)
		pass(time.Hour)
		stats := expectState(t, f, Paused, "there is no room for the header file: it needs 8 MiB, and gonn can write 6 MiB")
		if stats.File.Rows != 0 || stats.Complete || d.used() != 0 {
			t.Fatalf("without room the numbers are %+v", stats)
		}
		s.logged(t, "waits for space", 1)

		d.set(8_000_000)
		pass(lookEvery)
		has(t, f, from(1, s.last)...)
		expectState(t, f, Following, "")
		s.logged(t, givenBack, 0)
	})
}

// Rejected articles have an ID and no row. With a count they need no room, also when
// the rest of the disk is just large enough for what is left.
func TestTheRoomForTheFirstFileIsThatOfTheArticles(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.file.SegmentBlocks = 1000
		s.add(20_000)
		s.overwrite(5001, s.last)
		s.counts = false
		newDisk(s, 2_100_000)
		f := s.start(t)
		pass(time.Minute)
		expectState(t, f, Paused, "it needs 8 MiB")
		s.change(func() { s.counts = true })
		pass(lookEvery)
		has(t, f, from(1, 5000)...)
	})
}

// Something else fills the disk while the first file is made.
func TestAnUnfinishedFileIsGivenBack(t *testing.T) {
	t.Parallel()
	for name, fill := range map[string]func(s *site, d *disk){
		"less room": func(_ *site, d *disk) { d.set(3_000_000) },
		"low space": func(s *site, _ *disk) { s.change(func() { s.low = "low free space" }) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s := newSite(t)
				s.file.SegmentBlocks = 1000
				s.add(20_000)
				s.slow = time.Millisecond
				d := newDisk(s, 9_000_000)
				f := s.start(t)
				pass(5 * time.Second)
				if stats := expectState(t, f, Rebuilding, ""); stats.File.Bytes == 0 {
					t.Fatalf("after 5 s the numbers are %+v", stats)
				}
				fill(s, d)
				pass(2 * time.Second)
				if state, _ := f.State(); state != Paused || d.used() != 0 {
					t.Fatalf("the state is %v, and the file takes %d bytes", state, d.used())
				}
				s.logged(t, givenBack, 1)

				// The room comes and goes. It does not begin each time.
				for range 20 {
					s.change(func() { s.low = "" })
					d.set(9_000_000)
					pass(5 * time.Second)
					fill(s, d)
					pass(5 * time.Second)
				}
				s.logged(t, givenBack, 1)
				if d.lowest < 0 {
					t.Errorf("the disk had %d bytes too little", -d.lowest)
				}

				s.change(func() { s.low = "" })
				d.set(9_000_000)
				pass(lookEvery)
				expectState(t, f, Paused, "tries again at")
				pass(retryEvery)
				has(t, f, from(1, s.last)...)
				expectState(t, f, Following, "")
			})
		})
	}
}

// The operator who has made room need not wait.
func TestARebuildBeginsTheFirstFileAtOnce(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.file.SegmentBlocks = 1000
		s.add(5000)
		s.slow = time.Millisecond
		f := s.start(t)
		pass(2 * time.Second)
		s.change(func() { s.low = "low free space" })
		pass(2 * time.Second)
		s.change(func() { s.low = "" })
		pass(time.Minute)
		expectState(t, f, Paused, "tries again at")
		if err := f.Rebuild(); err != nil {
			t.Fatal(err)
		}
		pass(time.Minute)
		has(t, f, from(1, s.last)...)
	})
}

// A start adds the rows that were only in memory. That takes little room, and a
// file that lacks no more is not deleted for want of it.
func TestAStartWithLittleRoom(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.file.SegmentBlocks = 1000
		s.add(20_000)
		s.start(t).Stop()
		d := newDisk(s, 0)
		size := d.used()
		s.add(20)

		d.set(size + 500_000)
		f := s.start(t)
		pass(time.Hour)
		if stats := expectState(t, f, Paused, "no room"); stats.File.Bytes != size || stats.Complete {
			t.Fatalf("without room the numbers are %+v", stats)
		}
		d.set(size + 1_500_000)
		pass(lookEvery)
		has(t, f, from(1, s.last)...)
		expectState(t, f, Following, "")

		// It goes on with the feed, as the article store does.
		d.set(size)
		s.add(100)
		pass(lookEvery)
		has(t, f, from(1, s.last)...)
		expectState(t, f, Following, "")
		s.logged(t, givenBack, 0)
	})
}

// A start finds an unfinished file on a disk that is too full.
func TestAStartGivesAnUnfinishedFileBack(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.file.SegmentBlocks = 1000
		s.add(20_000)
		s.start(t).Stop()
		s.add(20_000)
		d := newDisk(s, 1<<40)
		s.low = "low free space"
		s.start(t)
		pass(lookEvery)
		if used := d.used(); used != 0 {
			t.Errorf("the unfinished file still takes %d bytes", used)
		}
	})
}

// If a smaller file would not fit after the old one is deleted, the old one stays.
func TestItKeepsTheOldFileIfNoSmallerOneFits(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		s.add(400)
		d := newDisk(s, 1<<40)
		f := s.start(t)
		s.overwrite(2, 300)
		d.set(d.used() + 100_000)
		pass(tendEvery + lookEvery)
		if stats := expectState(t, f, Following, ""); stats.File.Rows != 400 || !stats.Complete {
			t.Fatalf("the numbers are %+v", stats)
		}
		s.logged(t, notNow, 1)
	})
}

// While articles are filed and cannot be added, a search must not rely on the file.
func TestAFileThatCannotBeFollowedIsNotComplete(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s := newSite(t)
		var mu sync.Mutex
		var broken error
		s.file.WriteAt = func(file *os.File, data []byte, at int64) (int, error) {
			mu.Lock()
			defer mu.Unlock()
			if broken != nil {
				return 0, broken
			}
			return file.WriteAt(data, at)
		}
		fail := func(err error) {
			mu.Lock()
			defer mu.Unlock()
			broken = err
		}
		s.add(100)
		f := s.start(t)
		for _, err := range []error{syscall.EIO, syscall.ENOSPC} {
			fail(err)
			s.add(100)
			pass(time.Minute)
			stats, _ := f.Stats(t.Context())
			if f.Complete() || stats.Complete || stats.File.Rows == 0 || !strings.Contains(stats.Reason, err.Error()) {
				t.Fatalf("after %v the numbers are %+v", err, stats)
			}
			fail(nil)
			pass(failureRetry + lookEvery)
			if !f.Complete() {
				t.Fatalf("after %v the file does not become complete again", err)
			}
			has(t, f, from(1, s.last)...)
		}
	})
}
