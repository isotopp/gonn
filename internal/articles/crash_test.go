package articles_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cockroachdb/pebble/v2/vfs"

	"gonn/internal/articles"
)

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

// crashArticle is article n of the crash tests, in one to three groups, with
// a new week every 200 articles.
func crashArticle(n int) articles.Article {
	article := testArticle(n, []string{"a", "a.b", "c"}[:1+n%3]...)
	article.ArrivedAt = start.Add(time.Duration(n) * (week / 200))
	article.PostedAt = article.ArrivedAt
	return article
}

// fileForCrash files article n, which may withdraw an earlier one and record
// an owner. Every tenth fails after it has done so. It reports whether the
// article was acknowledged.
func fileForCrash(store *articles.Store, n int) (bool, error) {
	article := crashArticle(n)
	err := store.Record(context.Background(), article, func(f articles.Filing) error {
		if n%4 == 0 {
			if err := f.Withdraw(messageID(n - 1 - n%17)); err != nil {
				return err
			}
		}
		if n%5 == 0 {
			owner := articles.PostOwnership{AccountID: "reader", ExpiresAt: article.ArrivedAt.Add(time.Hour)}
			if err := f.RecordOwner(article.History, owner); err != nil {
				return err
			}
		}
		if n%10 == 0 {
			return errRefused
		}
		return nil
	})
	if errors.Is(err, errRefused) {
		return false, nil
	}
	return err == nil, err
}

var errRefused = errors.New("refused")

// expireForCrash is one round of expiry, with all it does to a store: the
// oldest articles are overwritten, some are withdrawn and cleared, and a week
// is forgotten. n is an article that was just filed. before is told what may
// be gone from now on: the articles that are cleared, and the ID of any other
// that is dated before cutoff and has no body.
func expireForCrash(store *articles.Store, n int, before func(cleared []articles.BufferReference, cutoff time.Time)) error {
	ctx, buffer := context.Background(), [16]byte{1}
	if err := store.SetMetabufTurn(ctx, "ring", articles.MetabufTurn{Member: "m", End: int64(n)}); err != nil {
		return err
	}
	entries, err := store.BufferReferencesAfter(ctx, buffer, 0, math.MaxInt64, 40)
	if err != nil {
		return err
	}
	cutoff := crashArticle(n).ArrivedAt.Add(-2 * week)
	before(entries, cutoff)
	if _, err := store.ClearOverwrittenReferences(ctx, "ring", entries); err != nil {
		return err
	}
	_, err = store.PruneHistory(ctx, cutoff)
	return err
}

// checkAfterCrash checks the store's rules, and that it has the promised
// articles. Then it files and expires, which must leave nothing behind and
// not use a number again.
func checkAfterCrash(store *articles.Store, promised []int) error {
	ctx, buffer := context.Background(), [16]byte{1}
	bodies, _, err := store.CheckRules(ctx)
	if err != nil {
		return err
	}
	before, err := store.GroupSummary(ctx, "a")
	if err != nil {
		return err
	}
	horizon, err := store.MetabufHorizon(ctx, "ring")
	if err != nil {
		return err
	}
	// Every article is in group a, and a failed one uses no number.
	if gone := before.High - int64(bodies); gone != 0 && horizon == 0 || gone < 0 {
		return fmt.Errorf("%d articles, the last number is %d, and the ring horizon %d", bodies, before.High, horizon)
	}
	// The oldest are always cleared first, and together with the horizon.
	if oldest, err := store.BufferReferencesAfter(ctx, buffer, 0, horizon, 1); err != nil || len(oldest) > 0 {
		return fmt.Errorf("the ring horizon is %d, but there is %+v, %v", horizon, oldest, err)
	}
	for _, n := range promised {
		if known, err := store.Known(ctx, messageID(n)); err != nil || !known {
			return fmt.Errorf("article %d of %d promised ones: known %v, %v", n, len(promised), known, err)
		}
	}
	if err := store.Record(ctx, crashArticle(999_999), nil); err != nil {
		return err
	}
	if after, err := store.GroupSummary(ctx, "a"); err != nil || after.High != before.High+1 {
		return fmt.Errorf("the last number was %d, and is %d after another filing, %v", before.High, after.High, err)
	}
	// Whatever was in progress, the next run finishes it.
	if err := store.MarkBufferUnavailable(ctx, buffer); err != nil {
		return err
	}
	entries, err := store.BufferReferencesAfter(ctx, buffer, 0, math.MaxInt64, math.MaxInt)
	if err != nil {
		return err
	}
	if _, err := store.ClearBodyReferences(ctx, entries); err != nil {
		return err
	}
	if _, err := store.PruneHistory(ctx, crashArticle(999_999).ArrivedAt.Add(10*week)); err != nil {
		return err
	}
	if bodies, history, err := store.CheckRules(ctx); err != nil || bodies != 0 || history != 0 {
		return fmt.Errorf("after all has expired: %d bodies and %d entries in history, %v", bodies, history, err)
	}
	return nil
}

// TestPowerLoss files from several connections, with syncs and expiry, and
// looks at what a power loss would leave at random moments. A store that opens
// keeps the rules, and has what the last sync covered and expiry may not have
// touched. GONN_POWER_LOSSES sets how many
// moments. The file layer has a harder test of its own for what can get lost
// on a disk.
func TestPowerLoss(t *testing.T) {
	t.Parallel()
	want := int64(times(t, "GONN_POWER_LOSSES", 300))
	var losses atomic.Int64
	slots := make(chan struct{}, 8)
	var all sync.WaitGroup
	for seed := uint64(0); losses.Load() < want; seed++ {
		slots <- struct{}{}
		all.Go(func() {
			defer func() { <-slots }()
			losses.Add(losePower(t, seed))
		})
	}
	all.Wait()
	t.Logf("%d power losses", losses.Load())
}

// losePower is the life of one store. It returns how often the power failed.
func losePower(t *testing.T, seed uint64) (losses int64) {
	mem := vfs.NewCrashableMem()
	var mu sync.Mutex
	random := rand.New(rand.NewPCG(seed, 3))
	var stored []int // the acknowledged articles
	synced := 0      // how many of them a sync covers
	type loss struct {
		disk     *vfs.MemFS
		promised []int
		gone     map[string]bool
		cutoff   time.Time
	}
	// What expiry may have removed: these bodies, and the history of those
	// dated before cutoff.
	gone, cutoff := map[string]bool{}, time.Time{}
	var found []loss
	disk := &testDisk{FS: mem}
	disk.before = func() {
		mu.Lock()
		defer mu.Unlock()
		if random.IntN(40) != 0 {
			return
		}
		config := vfs.CrashCloneCfg{UnsyncedDataPercent: []int{0, 100, random.IntN(101)}[random.IntN(3)], RNG: random}
		promised := stored[:synced:synced] // First: the sync may end meanwhile.
		found = append(found, loss{mem.CrashClone(config), promised, maps.Clone(gone), cutoff})
	}
	options := articles.Options{MemTableSize: 64 << 10, CacheSize: 1 << 20}
	store, err := articles.OpenOn(context.Background(), disk, "articles.pebble", options)
	if err != nil {
		t.Error(err)
		return 0
	}
	var filing sync.WaitGroup
	for worker := range 8 {
		filing.Go(func() {
			for n := worker + 1; n <= 1200; n += 8 {
				ok, err := fileForCrash(store, n)
				if err != nil {
					t.Error(err)
				}
				if ok {
					mu.Lock()
					stored = append(stored, n)
					mu.Unlock()
				}
				if n%50 != 0 {
					continue
				}
				mu.Lock()
				covered := len(stored)
				mu.Unlock()
				if err := store.Sync(context.Background()); err != nil {
					t.Error(err)
				}
				mu.Lock()
				synced = max(synced, covered)
				mu.Unlock()
			}
		})
	}
	filing.Go(func() {
		for n := 0; n < 1200; {
			mu.Lock()
			n = len(stored)*10/9 + 1 // Every tenth fails.
			mu.Unlock()
			err := expireForCrash(store, n, func(cleared []articles.BufferReference, before time.Time) {
				mu.Lock()
				defer mu.Unlock()
				for _, entry := range cleared {
					gone[entry.MessageID] = true
				}
				cutoff = before
			})
			if err != nil {
				t.Error(err)
				return
			}
		}
	})
	filing.Wait()
	if err := store.Close(context.Background()); err != nil {
		t.Error(err)
	}
	for i, loss := range found {
		store, err := articles.OpenOn(context.Background(), loss.disk, "articles.pebble", options)
		if err == nil {
			promised := slices.DeleteFunc(slices.Clone(loss.promised), func(n int) bool {
				return loss.gone[messageID(n)] && crashArticle(n).PostedAt.Before(loss.cutoff)
			})
			err = errors.Join(checkAfterCrash(store, promised), store.Close(context.Background()))
		}
		if err != nil {
			t.Errorf("seed %d, power loss %d: %v", seed, i, err)
		}
	}
	return int64(len(found))
}

// TestKill kills a process that files at full speed and forgets old weeks, and
// looks for every article that it acknowledged. All have their bodies, so
// none may be forgotten. GONN_KILLS sets how often.
func TestKill(t *testing.T) {
	if path := os.Getenv("GONN_KILL_PATH"); path != "" {
		fileUntilKilled(path)
	}
	t.Parallel()
	acknowledged := 0
	kills := times(t, "GONN_KILLS", 3)
	for i := range kills {
		path := filepath.Join(t.TempDir(), articles.Dirname)
		child := exec.Command(os.Args[0], "-test.run=^TestKill$")
		child.Env = append(os.Environ(), "GONN_KILL_PATH="+path)
		child.Stderr = os.Stderr
		out, err := child.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		var promised []int
		for reader := bufio.NewReader(out); ; {
			line, err := reader.ReadString('\n')
			if err != nil {
				break // The process is dead, and this line may be incomplete.
			}
			n, err := strconv.Atoi(strings.TrimSpace(line))
			if err != nil {
				t.Fatalf("the process says %q", line)
			}
			if promised = append(promised, n); len(promised) == 1 {
				time.AfterFunc(time.Duration(100+37*(i%10))*time.Millisecond, func() { _ = child.Process.Kill() })
			}
		}
		_ = child.Wait()
		if len(promised) == 0 {
			t.Fatal("the process filed nothing")
		}
		store := openStore(t, path, articles.Options{})
		if err := checkAfterCrash(store, promised); err != nil {
			t.Error(err)
		}
		acknowledged += len(promised)
	}
	t.Logf("%d kills, %d articles acknowledged", kills, acknowledged)
}

// fileUntilKilled is the process that TestKill kills. It ends by itself if
// nobody does.
func fileUntilKilled(path string) {
	fail := func(err error) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	store, err := articles.Open(context.Background(), path, articles.Options{MemTableSize: 1 << 20})
	if err != nil {
		fail(err)
	}
	var next atomic.Int64
	for range 32 {
		go func() {
			for {
				n := int(next.Add(1))
				ok, err := fileForCrash(store, n)
				if err != nil {
					fail(err)
				}
				if ok {
					if _, err := os.Stdout.WriteString(strconv.Itoa(n) + "\n"); err != nil {
						fail(err)
					}
				}
			}
		}()
	}
	go func() {
		for {
			if _, err := store.PruneHistory(context.Background(), crashArticle(int(next.Load())).ArrivedAt.Add(-2*week)); err != nil {
				fail(err)
			}
		}
	}()
	time.Sleep(30 * time.Second)
	os.Exit(0)
}
