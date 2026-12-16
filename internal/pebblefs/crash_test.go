package pebblefs_test

import (
	"bufio"
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cockroachdb/pebble/v2"
	"github.com/cockroachdb/pebble/v2/vfs"

	"gonn/internal/pebblefs"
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

// TestPowerLoss cuts the power while records are stored and rounds run. Of
// what was written and not synced, any part may be there afterwards. The
// database must open, have every record up to the last round, and no record
// without those before it. A failure names the seed, but the moment of the
// power loss also depends on the machine.
func TestPowerLoss(t *testing.T) {
	histories := (times(t, "GONN_POWER_LOSSES", 120) + lossesEach - 1) / lossesEach
	var failed, records atomic.Int64
	slots := make(chan struct{}, 8)
	var all sync.WaitGroup
	for seed := range uint64(histories) {
		slots <- struct{}{}
		all.Go(func() {
			defer func() { <-slots }()
			last, err := powerLoss(t, seed)
			if err != nil {
				failed.Add(1)
				t.Errorf("seed %d: %v", seed, err)
			}
			records.Add(int64(last))
		})
	}
	all.Wait()
	t.Logf("%d power losses in %d histories, %d of them failed, %d records recovered", histories*lossesEach, histories, failed.Load(), records.Load())
}

// lossesEach is how often the power fails in one history of a database. Each
// time Pebble starts from what the recovery before has left.
const lossesEach = 3

func powerLoss(t *testing.T, seed uint64) (last uint64, err error) {
	random := rand.New(rand.NewPCG(seed, 2))
	mem := newSite(t)
	for range lossesEach {
		s, err := openStore(mem, dbPath, options())
		if err != nil {
			return last, fmt.Errorf("open: %w", err)
		}
		kept, err := check(s.DB)
		if err != nil {
			return last, fmt.Errorf("%w, %d were synced", err, last)
		}
		if kept < last {
			return last, fmt.Errorf("%d records after a power loss, %d were synced", kept, last)
		}
		var stored, synced atomic.Uint64
		stored.Store(kept)
		synced.Store(kept)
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
				if err := s.sync(); err != nil {
					t.Error(err)
				}
				synced.Store(covered)
			}
		})
		for n, end := kept+1, kept+50+random.Uint64N(2000); n <= end; n++ {
			if err := s.commit(n); err != nil {
				return last, err
			}
			stored.Store(n)
		}
		last = synced.Load()
		mem = mem.CrashClone(vfs.CrashCloneCfg{UnsyncedDataPercent: random.IntN(101), RNG: random})
		close(stop)
		rounds.Wait()
		if err := s.close(); err != nil {
			return last, err
		}
	}
	s, err := openStore(mem, dbPath, options())
	if err != nil {
		return last, fmt.Errorf("open: %w", err)
	}
	kept, err := check(s.DB)
	if err == nil && kept < last {
		err = fmt.Errorf("%d records after a power loss, %d were synced", kept, last)
	}
	if err != nil {
		return kept, err
	}
	return kept, s.close()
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
