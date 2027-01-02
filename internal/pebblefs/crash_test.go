package pebblefs_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/cockroachdb/pebble/v2"
	"github.com/cockroachdb/pebble/v2/vfs"

	"github.com/isotopp/gonn/internal/pebblefs"
)

// With GONN_PEBBLE_ALONE=1 the two tests below run on Pebble without this
// package, in the way that comes closest: commits do not wait for a sync,
// and a round asks for one. It shows what the package is for.
var alone = os.Getenv("GONN_PEBBLE_ALONE") == "1"

// store is what the two tests need of a database.
type store struct {
	*pebble.DB
	commit func(n uint64) error
	sync   func() error
	close  func() error
}

func openStore(base vfs.FS, path string, opts *pebble.Options) (*store, error) {
	if alone {
		opts.FS, opts.FormatMajorVersion = base, pebble.FormatNewest
		db, err := pebble.Open(path, opts)
		if err != nil {
			return nil, err
		}
		return &store{
			DB:     db,
			commit: func(n uint64) error { return commit(db, n, pebble.NoSync) },
			sync:   func() error { return db.LogData(nil, pebble.Sync) },
			close:  db.Close,
		}, nil
	}
	disk := pebblefs.New(base)
	db, err := disk.Open(context.Background(), path, opts)
	if err != nil {
		return nil, err
	}
	return &store{
		DB:     db,
		commit: func(n uint64) error { return commit(db, n, pebble.Sync) },
		sync:   func() error { return disk.Sync(context.Background(), db) },
		close:  func() error { return disk.Close(context.Background(), db) },
	}, nil
}

// times returns how often to repeat a test: the value of the environment
// variable, or usual.
func times(t *testing.T, variable string, usual int) int {
	value := os.Getenv(variable)
	if value == "" {
		return usual
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		t.Fatalf("%s: %v", variable, err)
	}
	return n
}

// TestPowerLoss stores records, with rounds running and the disk full now and
// then, and stops before disk operations of every kind to look at what a
// power loss or a kill would leave at that moment. It also does so while
// Pebble recovers from a kill. The database must open and have every record
// that was promised, and no record without those before it. A failure names
// the seed, but what happens also depends on the machine.
func TestPowerLoss(t *testing.T) {
	t.Parallel()
	want := int64(times(t, "GONN_POWER_LOSSES", 2000))
	losses := &losses{t: t}
	slots := make(chan struct{}, 8)
	var all sync.WaitGroup
	for seed := uint64(0); losses.count.Load() < want; seed++ {
		slots <- struct{}{}
		all.Go(func() {
			defer func() { <-slots }()
			losses.history(seed)
		})
	}
	all.Wait()
	t.Logf("%d power losses and %d kills, %d of them failed", losses.count.Load(), losses.kills.Load(), losses.failed.Load())
}

type losses struct {
	t                    *testing.T
	count, kills, failed atomic.Int64
}

// dice is a random source for several goroutines.
type dice struct {
	mu sync.Mutex
	*rand.Rand
}

// hits returns true once in n times.
func (d *dice) hits(n int) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.IntN(n) == 0
}

// cut returns disk after a power loss. How much survives differs.
func (d *dice) cut(disk *lossyFS) *lossyFS {
	d.mu.Lock()
	defer d.mu.Unlock()
	percent := []int{0, 100, d.IntN(101), d.IntN(101)}[d.IntN(4)]
	return disk.afterPowerLoss(percent, d.IntN(2) == 0, d.Rand)
}

// rarely thins out the operations: one in so many is looked at. Most can go
// wrong just before a directory is synced. Writes matter least, and there
// are far more of them than of all others.
func rarely(c call) int {
	switch {
	case c.is("sync db"):
		return 2
	case c.op == "write":
		return 300
	default:
		return 60
	}
}

// history is the life of one database.
func (l *losses) history(seed uint64) {
	random := &dice{Rand: rand.New(rand.NewPCG(seed, 2))}
	disk := newLossyFS()
	var stored, synced atomic.Uint64
	var fullUntil atomic.Int64
	base := &faultyFS{FS: disk}
	base.before = func(c call) error {
		moment := fmt.Sprintf("seed %d, before %s %s", seed, c.op, c.name)
		if random.hits(rarely(c)) {
			promised := synced.Load()
			l.powerLoss(moment, random.cut(disk), promised)
		}
		if random.hits(4 * rarely(c)) {
			acknowledged, promised := stored.Load(), synced.Load()
			l.kill(moment, disk.afterKill(), acknowledged, promised, random)
		}
		// Pebble alone ends the process on a full disk.
		if alone || seed%4 != 1 || !slices.Contains([]string{"mkdir", "lock", "create", "open", "rename", "write", "sync"}, c.op) || c.is("sync db") {
			return nil
		}
		now := time.Now().UnixMilli()
		if random.hits(2000) {
			fullUntil.Store(now + 10)
		}
		if now < fullUntil.Load() {
			if c.op == "sync" {
				disk.failSync(c.name)
			}
			return syscall.ENOSPC
		}
		return nil
	}
	s, err := openStore(base, dbPath, options())
	if err != nil {
		l.t.Errorf("seed %d: %v", seed, err)
		return
	}
	stop := make(chan struct{})
	var rounds sync.WaitGroup
	rounds.Go(func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(time.Duration(seed%4) * time.Millisecond):
			}
			covered := stored.Load()
			if err := s.sync(); err == nil {
				synced.Store(covered)
			} else if !errors.Is(err, pebblefs.ErrFull) {
				l.t.Error(err)
			}
		}
	})
	for n := uint64(1); n <= 1500; n++ {
		if err := s.commit(n); err != nil {
			l.t.Error(err)
			break
		}
		stored.Store(n)
	}
	close(stop)
	rounds.Wait()
	if err := s.close(); err != nil && !errors.Is(err, pebblefs.ErrFull) {
		l.t.Error(err)
	}
}

func (l *losses) powerLoss(moment string, disk *lossyFS, promised uint64) {
	l.count.Add(1)
	l.recover(moment+", power loss", disk, promised)
}

// kill opens the database after a kill. If the power fails while it does,
// what the first process had synced must be there. Once the database is
// open, everything must.
func (l *losses) kill(moment string, disk *lossyFS, acknowledged, promised uint64, random *dice) {
	if alone {
		acknowledged = promised // Pebble promises no more. See TestKill.
	}
	l.kills.Add(1)
	base := &faultyFS{FS: disk, before: func(c call) error {
		if random.hits(10) {
			l.powerLoss(fmt.Sprintf("%s, kill, before %s %s", moment, c.op, c.name), random.cut(disk), promised)
		}
		return nil
	}}
	l.recover(moment+", kill", base, acknowledged)
	l.powerLoss(moment+", kill, restart", random.cut(disk), acknowledged)
}

// recover checks what is left of a database, opens it, and looks for the
// records. Nothing of it may count as damage.
func (l *losses) recover(moment string, disk vfs.FS, promised uint64) {
	var err error
	if !alone {
		err = pebblefs.Verify(context.Background(), disk, dbPath, options())
	}
	var s *store
	if err == nil {
		s, err = openStore(disk, dbPath, options())
	}
	if err != nil {
		l.failed.Add(1)
		l.t.Errorf("%s: open: %v", moment, err)
		return
	}
	last, err := check(s.DB)
	if err == nil && last < promised {
		err = fmt.Errorf("%d records, %d were promised", last, promised)
	}
	if err := errors.Join(err, s.close()); err != nil {
		l.failed.Add(1)
		l.t.Errorf("%s: %v", moment, err)
	}
}

// TestKill kills a process that stores records as fast as it can, and looks
// for every record that it acknowledged. Rounds run only every other time:
// an acknowledged record must not depend on them.
func TestKill(t *testing.T) {
	if path := os.Getenv("GONN_KILL_PATH"); path != "" {
		storeUntilKilled(path, os.Getenv("GONN_KILL_ROUNDS") == "1")
	}
	t.Parallel()
	acknowledged, lost := uint64(0), uint64(0)
	kills := times(t, "GONN_KILLS", 4)
	for i := range kills {
		path := filepath.Join(t.TempDir(), "db")
		child := exec.Command(os.Args[0], "-test.run=^TestKill$")
		child.Env = append(os.Environ(), "GONN_KILL_PATH="+path, "GONN_KILL_ROUNDS="+strconv.Itoa(i%2))
		child.Stderr = os.Stderr
		out, err := child.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		last := uint64(0)
		for reader := bufio.NewReader(out); ; {
			line, err := reader.ReadString('\n')
			if err != nil {
				break // the process is dead, and this line may be incomplete
			}
			if last, err = strconv.ParseUint(strings.TrimSpace(line), 10, 64); err != nil {
				t.Fatalf("the process says %q", line)
			}
			if last == 1 {
				time.AfterFunc(time.Duration(100+37*(i%10))*time.Millisecond, func() { _ = child.Process.Kill() })
			}
		}
		_ = child.Wait()
		if last == 0 {
			t.Fatal("the process stored nothing")
		}
		s, err := openStore(vfs.Default, path, killOptions())
		if err != nil {
			t.Fatal(err)
		}
		kept, err := check(s.DB)
		if err != nil {
			t.Error(err)
		}
		if err := s.close(); err != nil {
			t.Error(err)
		}
		acknowledged += last
		lost += last - min(last, kept)
	}
	t.Logf("%d kills, %d records acknowledged, %d lost", kills, acknowledged, lost)
	if lost > 0 {
		t.Errorf("%d acknowledged records are lost", lost)
	}
}

// killOptions changes the log less often, because that syncs to a real disk.
func killOptions() *pebble.Options {
	opts := options()
	opts.MemTableSize = 1 << 20
	return opts
}

// storeUntilKilled is the process that TestKill kills. It ends by itself if
// nobody does.
func storeUntilKilled(path string, rounds bool) {
	fail := func(err error) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	s, err := openStore(vfs.Default, path, killOptions())
	if err != nil {
		fail(err)
	}
	if rounds {
		go func() {
			for {
				time.Sleep(5 * time.Millisecond)
				if err := s.sync(); err != nil {
					fail(err)
				}
			}
		}()
	}
	for n, began := uint64(1), time.Now(); time.Since(began) < 30*time.Second; n++ {
		if err := s.commit(n); err != nil {
			fail(err)
		}
		if _, err := fmt.Println(n); err != nil {
			fail(err)
		}
	}
	os.Exit(0)
}
