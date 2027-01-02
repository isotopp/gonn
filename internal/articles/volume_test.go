package articles_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/cockroachdb/pebble/v2/vfs"

	"github.com/isotopp/gonn/internal/articles"
)

// The variables of TestFullVolume.
const (
	fullVolumeEnv = "GONN_FULL_VOLUME"
	fullRestEnv   = "GONN_FULL_VOLUME_REST"
)

// TestFullVolume fills a real filesystem again and again while articles are
// filed. It runs only if GONN_FULL_VOLUME names a directory on it, which must
// be writable. For a minute or so the filesystem has no space for anybody else,
// so nothing else should use it.
//
// A volume of 200 MB is enough; on a smaller one the test's own articles fill
// it for good. On a larger one the test first takes all but
// GONN_FULL_VOLUME_REST MiB, 512 if not set, with a file that it removes at the
// end. On Linux that is quick also on a large volume; elsewhere the file is
// written. A test that is killed leaves the directory gonn-full-volume-* behind.
//
// Run it without the tag gonnnosync, so that the store syncs.
func TestFullVolume(t *testing.T) {
	volume := os.Getenv(fullVolumeEnv)
	if volume == "" {
		t.Skip("set " + fullVolumeEnv + " to a directory on a volume that may be filled")
	}
	rest := uint64(512)
	if value := os.Getenv(fullRestEnv); value != "" {
		var err error
		if rest, err = strconv.ParseUint(value, 10, 32); err != nil || rest < 200 {
			t.Fatalf("%s=%q: want at least 200 MiB", fullRestEnv, value)
		}
	}
	dir, err := os.MkdirTemp(volume, "gonn-full-volume-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	ballast := newBallast(t, filepath.Join(dir, "ballast"))
	ballast.leave(rest << 20)
	defer ballast.remove()

	path := filepath.Join(dir, articles.Dirname)
	// Small memtables, so that the store writes tables and compacts them all
	// the time.
	options := articles.Options{CacheSize: 8 << 20, MemTableSize: 256 << 10}
	store := openStore(t, path, options)
	var next atomic.Int64
	var mu sync.Mutex
	var acknowledged []int
	const filers = 16
	for round := range 8 {
		var filing sync.WaitGroup
		stop := make(chan struct{})
		stopped := func() bool {
			select {
			case <-stop:
				return true
			default:
				return false
			}
		}
		for range filers {
			filing.Go(func() {
				for !stopped() {
					n := int(next.Add(1))
					err := store.Record(context.Background(), testArticle(n, "a", "b"), nil)
					switch {
					case err == nil:
						mu.Lock()
						acknowledged = append(acknowledged, n)
						mu.Unlock()
					case errors.Is(err, syscall.ENOSPC):
						time.Sleep(time.Millisecond)
					default:
						t.Errorf("round %d: Record: %v", round, err)
						return
					}
				}
			})
		}
		syncs, refused := 0, 0
		filing.Go(func() {
			for !stopped() {
				if err := store.Sync(context.Background()); err != nil && !errors.Is(err, syscall.ENOSPC) {
					t.Errorf("round %d: Sync: %v", round, err)
					return
				} else if err != nil {
					refused++
				}
				syncs++
				time.Sleep(20 * time.Millisecond)
			}
		})
		time.Sleep(time.Second)

		// No space at all from one moment to the next, for a second.
		fill := newBallast(t, filepath.Join(dir, "fill"))
		for began := time.Now(); time.Since(began) < time.Second; time.Sleep(5 * time.Millisecond) {
			fill.leave(0)
		}
		waitForState(t, store, articles.Full)
		mu.Lock()
		some := acknowledged[len(acknowledged)/2]
		mu.Unlock()
		began := time.Now()
		if _, err := store.Token(t.Context(), messageID(some)); err != nil {
			t.Errorf("round %d: Token on a full disk: %v", round, err)
		}
		if took := time.Since(began); took > time.Second {
			t.Errorf("round %d: a read on a full disk took %v", round, took)
		}

		if round%2 == 0 {
			// There is space again, and everything goes on.
			fill.remove()
			began := time.Now()
			waitForState(t, store, articles.Running)
			filed := len(acknowledged)
			for began := time.Now(); ; time.Sleep(time.Millisecond) {
				mu.Lock()
				now := len(acknowledged)
				mu.Unlock()
				if now > filed+1000 {
					break
				} else if time.Since(began) > 20*time.Second {
					t.Fatalf("round %d: filing does not go on", round)
				}
			}
			t.Logf("round %d: %d articles; %d of %d syncs refused; filing went on %v after there was space",
				round, filed, refused, syncs, time.Since(began).Round(time.Millisecond))
			close(stop)
			filing.Wait()
		} else {
			// gonn stops, and starts on the full disk.
			began := time.Now()
			store.StopWaiting()
			close(stop)
			_ = within(t, "filing after StopWaiting", func() error { filing.Wait(); return nil })
			closed := store.Close(context.Background())
			took := time.Since(began)
			if took > 5*time.Second {
				t.Errorf("round %d: stopping took %v", round, took)
			}
			var waited atomic.Bool
			opening := options
			opening.Waiting = func(why error) { waited.Store(waited.Load() || why != nil) }
			opened := make(chan error, 1)
			// A store that gave up keeps its directory locked until the process
			// ends, so the next start is on a copy of the directory, which also
			// needs space. So make some, take the rest again, and then start.
			fill.remove()
			copied := filepath.Join(dir, "copy")
			if err := os.CopyFS(copied, os.DirFS(path)); err != nil {
				t.Fatal(err)
			}
			old := path
			path = filepath.Join(dir, strconv.Itoa(round)+"-"+articles.Dirname)
			if err := errors.Join(os.Rename(copied, path), os.RemoveAll(old)); err != nil {
				t.Fatal(err)
			}
			fill = newBallast(t, filepath.Join(dir, "fill"))
			fill.leave(0)
			go func() {
				var err error
				store, err = articles.Open(context.Background(), path, opening)
				opened <- err
			}()
			select {
			case err = <-opened:
				opened <- err
			case <-time.After(time.Second):
			}
			fill.remove()
			if err := within(t, "the start", func() error { return <-opened }); err != nil {
				t.Fatalf("round %d: start: %v", round, err)
			}
			t.Logf("round %d: %d articles; %d of %d syncs refused; stopped in %v (%v); the start waited for space: %v",
				round, len(acknowledged), refused, syncs, took.Round(time.Millisecond), closed, waited.Load())
		}
		if state, err := store.State(); state == articles.Failed {
			t.Fatalf("round %d: the full disk counts as failed: %v", round, err)
		}
		for _, n := range acknowledged {
			if known, err := store.KnownForOffer(t.Context(), messageID(n), start); err != nil || !known {
				t.Fatalf("round %d: the acknowledged article %d: %v, %v", round, n, known, err)
			}
		}
		checkRules(t, store)
	}
	if err := store.Close(context.Background()); err != nil {
		t.Error(err)
	}
}

// ballast is a file that takes the space of a volume.
type ballast struct {
	t    testing.TB
	path string
	file vfs.File
	size int64
}

func newBallast(t testing.TB, path string) *ballast {
	t.Helper()
	file, err := vfs.Default.Create(path, vfs.WriteCategoryUnspecified)
	if err != nil {
		t.Fatal(err)
	}
	return &ballast{t: t, path: path, file: file}
}

func (b *ballast) free() uint64 {
	b.t.Helper()
	usage, err := vfs.Default.GetDiskUsage(filepath.Dir(b.path))
	if err != nil {
		b.t.Fatal(err)
	}
	return usage.AvailBytes
}

// leave takes space until only rest bytes are free. With a rest of 0 it goes on
// until not even a block is left.
func (b *ballast) leave(rest uint64) {
	b.t.Helper()
	const block = 4096
	data := make([]byte, 1<<20)
	for i := range data {
		data[i] = byte(i * 7)
	}
	reserving := true
	for size := int64(1 << 30); size >= block; {
		if rest > 0 {
			free := b.free()
			if free < rest+block {
				return
			}
			size = min(size, int64(free-rest)/block*block)
		}
		var err error
		if reserving {
			before := b.free()
			if err = b.file.Preallocate(b.size, size); err == nil && b.free() >= before {
				reserving = false // It does nothing here.
				continue
			}
		} else {
			size = min(size, int64(len(data)))
			_, err = b.file.WriteAt(data[:size], b.size)
		}
		switch {
		case err == nil:
			b.size += size
		case errors.Is(err, syscall.ENOSPC):
			size /= 2
		case reserving:
			reserving = false
		default:
			b.t.Fatal(err)
		}
	}
}

func (b *ballast) remove() {
	_ = b.file.Close()
	if err := os.Remove(b.path); err != nil {
		b.t.Error(err)
	}
}
