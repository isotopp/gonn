package articles_test

import (
	"bufio"
	"context"
	"errors"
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
	article.ArrivedAt = start.Add(time.Duration(n) * 7 * 24 * time.Hour / 200)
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

// checkAfterCrash checks the store's rules, and that it has the promised
// articles. It goes on filing, which must not use a number again.
func checkAfterCrash(store *articles.Store, promised []int) error {
	ctx := context.Background()
	bodies, _, err := store.CheckRules(ctx)
	if err != nil {
		return err
	}
	before, err := store.GroupSummary(ctx, "a")
	if err != nil {
		return err
	}
	// Every article is in group a, and a failed one uses no number.
	if before.High != int64(bodies) {
		return fmt.Errorf("%d articles, but the last number is %d", bodies, before.High)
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
	return nil
}

// TestPowerLoss files from several connections, with syncs, and looks at what
// a power loss would leave at random moments. A store that opens keeps the
// rules, and has what the last sync covered. GONN_POWER_LOSSES sets how many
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
	}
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
		found = append(found, loss{mem.CrashClone(config), promised})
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
	filing.Wait()
	if err := store.Close(); err != nil {
		t.Error(err)
	}
	for i, loss := range found {
		store, err := articles.OpenOn(context.Background(), loss.disk, "articles.pebble", options)
		if err == nil {
			err = errors.Join(checkAfterCrash(store, loss.promised), store.Close())
		}
		if err != nil {
			t.Errorf("seed %d, power loss %d: %v", seed, i, err)
		}
	}
	return int64(len(found))
}

// TestKill kills a process that files at full speed, and looks for every
// article that it acknowledged. GONN_KILLS sets how often.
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
	time.Sleep(30 * time.Second)
	os.Exit(0)
}
