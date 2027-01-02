package articles_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/cockroachdb/pebble/v2/vfs"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/pebblefs"
	"github.com/isotopp/gonn/internal/spool"
)

var start = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

// openStore opens a store on a real disk.
func openStore(t testing.TB, path string, options articles.Options) *articles.Store {
	t.Helper()
	store, err := articles.Open(t.Context(), path, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close(context.Background()) })
	return store
}

// openOn opens the store on a disk in memory.
func openOn(t testing.TB, disk vfs.FS, options articles.Options) *articles.Store {
	t.Helper()
	store, err := articles.OpenOn(t.Context(), disk, "articles.pebble", options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close(context.Background()) })
	return store
}

func newDisk() *testDisk { return &testDisk{FS: vfs.NewMem()} }

func messageID(n int) string { return fmt.Sprintf("<%d@example.net>", n) }

// testArticle is article n, which arrived n seconds after start.
func testArticle(n int, groups ...string) articles.Article {
	at := start.Add(time.Duration(n) * time.Second)
	return articles.Article{
		History: articles.History{MessageID: messageID(n), PostedAt: at, ArrivedAt: at},
		Body: &articles.BodyMetadata{
			Token:      spool.Token{BufferID: [16]byte{1}, Position: int64(n), Length: 100},
			Newsgroups: groups, FiledGroups: groups,
		},
	}
}

func mustRecord(t testing.TB, store *articles.Store, article articles.Article) {
	t.Helper()
	if err := store.Record(t.Context(), article, nil); err != nil {
		t.Fatal(err)
	}
}

func checkRules(t testing.TB, store *articles.Store) (bodies, history int) {
	t.Helper()
	bodies, history, err := store.CheckRules(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return bodies, history
}

// within fails the test if fn takes longer than a stopped disk may hold it up.
func within(t testing.TB, what string, fn func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- fn() }()
	select {
	case err := <-done:
		return err
	case <-time.After(20 * time.Second):
		t.Fatalf("%s hangs", what)
		return nil
	}
}

func waitForState(t testing.TB, store *articles.Store, want articles.State) {
	t.Helper()
	for began := time.Now(); ; time.Sleep(time.Millisecond) {
		state, err := store.State()
		if state == want {
			return
		}
		if time.Since(began) > 20*time.Second {
			t.Fatalf("the state is %v, %v; want %v", state, err, want)
		}
	}
}

// blocks numbers the articles that block files, far above all others.
var blocks atomic.Int64

func init() { blocks.Store(1_000_000) }

// block occupies the writer until the returned function is called, so that
// what is filed meanwhile shares a batch.
func block(t testing.TB, store *articles.Store) (release func()) {
	t.Helper()
	blocked, released := make(chan struct{}), make(chan struct{})
	result := make(chan error, 1)
	go func() {
		result <- store.Record(context.Background(), testArticle(int(blocks.Add(1)), "block"), func(articles.Filing) error {
			close(blocked)
			<-released
			return nil
		})
	}()
	<-blocked
	return func() {
		close(released)
		if err := <-result; err != nil {
			t.Error(err)
		}
	}
}

// settle gives filings that were just started the time to queue. If it is too
// short, the test checks less but does not fail.
func settle() { time.Sleep(20 * time.Millisecond) }

func TestOneArticleFromManyConnectionsIsStoredOnce(t *testing.T) {
	t.Parallel()
	store := openStore(t, filepath.Join(t.TempDir(), articles.Dirname), articles.Options{})
	const connections, ids = 50, 40
	var accepted, known atomic.Int64
	var all sync.WaitGroup
	for range connections {
		all.Go(func() {
			for n := range ids {
				switch err := store.Record(t.Context(), testArticle(n, "local.test"), nil); {
				case err == nil:
					accepted.Add(1)
				case errors.Is(err, articles.ErrKnown):
					known.Add(1)
				default:
					t.Error(err)
				}
			}
		})
	}
	all.Wait()
	if accepted.Load() != ids || known.Load() != (connections-1)*ids {
		t.Errorf("accepted %d and refused %d filings of %d articles by %d connections", accepted.Load(), known.Load(), ids, connections)
	}
	if summary, err := store.GroupSummary(t.Context(), "local.test"); err != nil || summary.Count != ids || summary.High != ids {
		t.Errorf("GroupSummary = %+v, %v; want %d articles", summary, err, ids)
	}
	if bodies, history := checkRules(t, store); bodies != ids || history != ids {
		t.Errorf("%d bodies and %d entries in history, want %d", bodies, history, ids)
	}
}

// A filing can wait for the writer while so much else is committed that the
// writer no longer remembers what came since its search.
func TestDuplicateThatWaitedLongIsRefused(t *testing.T) {
	t.Parallel()
	store := openOn(t, newDisk(), articles.Options{BatchSize: 1})
	release := block(t, store)
	var accepted atomic.Int64
	var all sync.WaitGroup
	file := func(n int) {
		all.Go(func() {
			if err := store.Record(t.Context(), testArticle(n, "local.test"), nil); err == nil {
				accepted.Add(1)
			} else if !errors.Is(err, articles.ErrKnown) {
				t.Error(err)
			}
		})
	}
	file(0)
	settle()
	for n := range articles.RecentCommits + 10 {
		file(n + 1)
	}
	settle()
	file(0)
	settle()
	release()
	all.Wait()
	if want := int64(articles.RecentCommits + 11); accepted.Load() != want {
		t.Errorf("accepted %d filings of %d articles", accepted.Load(), want)
	}
	checkRules(t, store)
}

// A failed filing undoes its own changes and no others, also when they touch
// what its neighbours in the batch have just written.
func TestFailedFilingLeavesItsBatchAlone(t *testing.T) {
	t.Parallel()
	store := openOn(t, newDisk(), articles.Options{})
	mustRecord(t, store, testArticle(1, "a"))
	refused := errors.New("refused")
	var all sync.WaitGroup
	file := func(n int, want error, apply func(articles.Filing) error) {
		all.Go(func() {
			if err := store.Record(t.Context(), testArticle(n, "a", "b"), apply); !errors.Is(err, want) {
				t.Errorf("article %d: %v, want %v", n, err, want)
			}
		})
		settle()
	}
	release := block(t, store)
	file(2, nil, nil)
	file(3, refused, func(f articles.Filing) error {
		owner := articles.PostOwnership{AccountID: "reader", ExpiresAt: start.Add(time.Hour)}
		return errors.Join(f.Withdraw(messageID(1)), f.Withdraw(messageID(2)),
			f.RecordOwner(testArticle(3).History, owner), refused)
	})
	file(4, nil, func(f articles.Filing) error {
		for n, want := range map[int]error{1: nil, 2: nil, 3: spool.ErrUnavailable, 4: nil} {
			if _, err := f.Token(messageID(n)); !errors.Is(err, want) {
				t.Errorf("Token of article %d in the next filing: %v, want %v", n, err, want)
			}
		}
		return f.Withdraw(messageID(2))
	})
	release()
	all.Wait()
	// Article 3 comes again, without a trace of the first time.
	file(3, nil, nil)
	all.Wait()

	for group, want := range map[string][]articles.GroupArticle{
		"a": {{1, messageID(1)}, {3, messageID(4)}, {4, messageID(3)}},
		"b": {{2, messageID(4)}, {3, messageID(3)}},
	} {
		got, err := store.GroupArticles(t.Context(), group, 0, 100, 100)
		if err != nil || fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("group %s: %v, %v; want %v", group, got, err, want)
		}
	}
	if _, owned, err := store.OwnedPostKey(t.Context(), messageID(3), "reader", start); owned || err != nil {
		t.Errorf("the owner of the failed filing is there: %v, %v", owned, err)
	}
	checkRules(t, store)
}

// US-03: a copy is recognized weeks later, at the limits of what admission
// lets through, although only some weeks are searched.
func TestLateCopiesAreKnown(t *testing.T) {
	t.Parallel()
	const window = 90 * day
	path := filepath.Join(t.TempDir(), articles.Dirname)
	store := openStore(t, path, articles.Options{})
	n := 0
	var filed []articles.Article
	for _, arrived := range []time.Time{thursday.Add(-1), thursday, thursday.Add(3 * day)} {
		for _, posted := range []time.Time{arrived.Add(day), arrived, arrived.Add(-window)} {
			n++
			article := testArticle(n, "local.test")
			article.ArrivedAt, article.PostedAt = arrived, posted
			mustRecord(t, store, article)
			filed = append(filed, article)
		}
	}
	// Rejected articles are remembered under the date of their arrival.
	rejected := articles.History{MessageID: "<rejected@example.net>", PostedAt: thursday, ArrivedAt: thursday}
	if err := store.Remember(t.Context(), rejected); err != nil {
		t.Fatal(err)
	}
	for week := range 12 {
		// So that there are weeks to search in vain.
		n++
		later := testArticle(n, "local.test")
		later.ArrivedAt = thursday.Add(time.Duration(week) * 7 * day)
		later.PostedAt = later.ArrivedAt
		mustRecord(t, store, later)
	}
	if err := store.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	store = openStore(t, path, articles.Options{})
	for _, article := range filed {
		article.ArrivedAt = article.PostedAt.Add(window)
		if err := store.Record(t.Context(), article, nil); !errors.Is(err, articles.ErrKnown) {
			t.Errorf("a copy of %s, posted %v, at %v: %v", article.MessageID, article.PostedAt, article.ArrivedAt, err)
		}
	}
	rejected.PostedAt = rejected.PostedAt.Add(60 * day)
	rejected.ArrivedAt = rejected.PostedAt
	if err := store.Remember(t.Context(), rejected); !errors.Is(err, articles.ErrKnown) {
		t.Errorf("a rejected article that comes again: %v", err)
	}
	checkRules(t, store)
}

// The Bloom filters answer a search for an unknown ID, also in the last
// level, which Pebble leaves out unless it is asked.
func TestUnknownIDsReadNoTables(t *testing.T) {
	t.Parallel()
	disk := newDisk()
	store := openOn(t, disk, articles.Options{MemTableSize: 256 << 10})
	const filings = 20_000
	var all sync.WaitGroup
	for worker := range 100 {
		all.Go(func() {
			for n := worker; n < filings; n += 100 {
				if err := store.Remember(t.Context(), testArticle(n).History); err != nil {
					t.Error(err)
				}
			}
		})
	}
	all.Wait()
	// A new store has no blocks in memory.
	if err := store.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	store = openOn(t, disk, articles.Options{})
	count := func(first int, want bool) int64 {
		before := disk.reads.Load()
		for n := first; n < first+1000; n++ {
			if known, err := store.KnownForOffer(t.Context(), messageID(n), start); err != nil || known != want {
				t.Fatalf("KnownForOffer of article %d = %v, %v; want %v", n, known, err, want)
			}
		}
		return disk.reads.Load() - before
	}
	unknown, known := count(filings, false), count(0, true)
	t.Logf("1000 unknown IDs read %d blocks, 1000 known ones %d", unknown, known)
	if unknown > known/2 {
		t.Errorf("1000 unknown IDs read %d blocks, 1000 known ones %d", unknown, known)
	}
}

func TestSyncCoversWhatWasFiled(t *testing.T) {
	t.Parallel()
	disk := newDisk()
	store := openOn(t, disk, articles.Options{})
	if store.Changed() {
		t.Error("a new store has changes")
	}
	mustRecord(t, store, testArticle(1, "a"))
	if !store.Changed() {
		t.Error("Changed = false after a filing")
	}
	before := disk.syncs.Load()
	if err := store.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if store.Changed() || disk.syncs.Load() == before {
		t.Errorf("after Sync: Changed = %v, %d syncs of the log", store.Changed(), disk.syncs.Load()-before)
	}
	stats := store.SyncStats()
	if stats.Syncs != 1 || stats.Durations.Count != 1 {
		t.Errorf("SyncStats = %+v after one sync", stats)
	}

	// A refused filing changes nothing, and an idle store is not synced.
	if err := store.Record(t.Context(), testArticle(1, "a"), nil); !errors.Is(err, articles.ErrKnown) {
		t.Fatal(err)
	}
	if err := store.Record(t.Context(), testArticle(2, "a"), func(articles.Filing) error { return errors.New("refused") }); err == nil {
		t.Fatal("a filing succeeded although its callback failed")
	}
	before = disk.syncs.Load()
	if err := store.Sync(t.Context()); err != nil || store.Changed() {
		t.Errorf("Sync of an idle store: %v, Changed = %v", err, store.Changed())
	}
	if after := disk.syncs.Load(); after != before || store.SyncStats().Syncs != 1 {
		t.Errorf("an idle store was synced")
	}
	if filings := store.FilingStats(); filings.Items != 2 || filings.Batches != 2 || filings.Busy <= 0 || filings.Durations.Count != 2 {
		t.Errorf("FilingStats = %+v after two filings that reached the writer", filings)
	}

	if err := store.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if store = openOn(t, disk, articles.Options{}); store.Changed() {
		t.Error("a store that was opened again has changes")
	}
}

// permanent reports whether an error says that the store has failed for good.
func permanent(err error) bool {
	var failure *pebblefs.Failure
	return errors.As(err, &failure) && failure.Permanent()
}

// The hooks in Options.Faults reach a store in a real directory, also in a
// build that does not sync.
func TestFaults(t *testing.T) {
	t.Parallel()
	var writing, syncing, free atomic.Pointer[error]
	call := func(hook *atomic.Pointer[error]) error {
		if err := hook.Load(); err != nil {
			return *err
		}
		return nil
	}
	store, err := articles.Open(t.Context(), filepath.Join(t.TempDir(), articles.Dirname), articles.Options{Faults: articles.Faults{
		Write: func(string) error { return call(&writing) },
		Sync:  func(string) error { return call(&syncing) },
		Free: func(string) (uint64, error) {
			if call(&free) != nil {
				return 0, nil
			}
			return 1 << 40, nil
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close(context.Background())
	mustRecord(t, store, testArticle(1, "a"))
	noSpace := error(syscall.ENOSPC)

	free.Store(&noSpace)
	waitForState(t, store, articles.Full)
	if err := store.Record(t.Context(), testArticle(2, "a"), nil); !errors.Is(err, syscall.ENOSPC) || permanent(err) {
		t.Errorf("Record without free space: %v", err)
	}
	free.Store(nil)
	waitForState(t, store, articles.Running)

	writing.Store(&noSpace)
	held := make(chan error, 1)
	go func() { held <- store.Record(t.Context(), testArticle(3, "a"), nil) }()
	waitForState(t, store, articles.Full)
	writing.Store(nil)
	if err := within(t, "the held filing", func() error { return <-held }); err != nil {
		t.Errorf("the held filing: %v", err)
	}
	waitForState(t, store, articles.Running)

	// A sync waits for space too. Any other error of it is a failure.
	syncing.Store(&noSpace)
	if err := store.Sync(t.Context()); !errors.Is(err, syscall.ENOSPC) || permanent(err) {
		t.Errorf("Sync without space: %v", err)
	}
	syncing.Store(nil)
	waitForState(t, store, articles.Running)
	broken := error(syscall.EIO)
	syncing.Store(&broken)
	if err := store.Sync(t.Context()); !errors.Is(err, syscall.EIO) || !permanent(err) {
		t.Errorf("Sync on a broken disk: %v", err)
	}
}

// US-07: every caller gets the error, and reading goes on.
func TestFailingDisk(t *testing.T) {
	t.Parallel()
	for _, op := range []string{"write", "sync"} {
		t.Run(op, func(t *testing.T) {
			t.Parallel()
			disk := newDisk()
			store := openOn(t, disk, articles.Options{})
			mustRecord(t, store, testArticle(1, "a"))
			disk.failOn(op, syscall.EIO)

			if op == "write" {
				var all sync.WaitGroup
				for n := range 20 { // One of them meets the error, and the others wait behind it.
					all.Go(func() {
						if err := store.Record(context.Background(), testArticle(10+n, "a"), nil); !errors.Is(err, syscall.EIO) {
							t.Errorf("Record: %v", err)
						}
					})
				}
				_ = within(t, "Record", func() error { all.Wait(); return nil })
			}
			for range 2 {
				if err := within(t, "Sync", func() error { return store.Sync(context.Background()) }); !errors.Is(err, syscall.EIO) {
					t.Errorf("Sync: %v", err)
				}
			}
			disk.heal() // Too late.
			if state, err := store.State(); state != articles.Failed || !errors.Is(err, syscall.EIO) || !permanent(err) || !store.Changed() {
				t.Errorf("State = %v, %v, Changed = %v", state, err, store.Changed())
			}
			if err := within(t, "Record", func() error {
				return store.Record(context.Background(), testArticle(2, "a"), nil)
			}); !errors.Is(err, syscall.EIO) {
				t.Errorf("Record after the failure: %v", err)
			}
			if _, err := store.Token(t.Context(), messageID(1)); err != nil {
				t.Errorf("Token after the failure: %v", err)
			}
			if err := within(t, "Close", func() error { return store.Close(context.Background()) }); !errors.Is(err, syscall.EIO) {
				t.Errorf("Close: %v", err)
			}
		})
	}
}

// US-06: what is being filed waits for space, everything else goes on.
func TestFullDisk(t *testing.T) {
	t.Parallel()
	disk := newDisk()
	store := openOn(t, disk, articles.Options{})
	mustRecord(t, store, testArticle(1, "a"))
	disk.fill()
	waiting := make(chan error, 1)
	go func() { waiting <- store.Record(context.Background(), testArticle(2, "a"), nil) }()
	waitForState(t, store, articles.Full)

	if err := within(t, "Record", func() error {
		return store.Record(context.Background(), testArticle(3, "a"), nil)
	}); !errors.Is(err, syscall.ENOSPC) {
		t.Errorf("Record on a full disk: %v", err)
	}
	if _, err := store.Token(t.Context(), messageID(1)); err != nil {
		t.Errorf("Token on a full disk: %v", err)
	}
	if err := within(t, "Sync", func() error { return store.Sync(context.Background()) }); !errors.Is(err, syscall.ENOSPC) || !store.Changed() {
		t.Errorf("Sync on a full disk: %v, Changed = %v", err, store.Changed())
	}
	select {
	case err := <-waiting:
		t.Fatalf("the filing did not wait for space: %v", err)
	default:
	}
	disk.heal()
	if err := within(t, "the waiting filing", func() error { return <-waiting }); err != nil {
		t.Errorf("the filing that waited: %v", err)
	}
	waitForState(t, store, articles.Running)
	mustRecord(t, store, testArticle(3, "a"))
	checkRules(t, store)
}

// US-06: the disk fills up again and again while articles are filed. All that is
// accepted is there, and reads go on while the disk is full.
func TestDiskFullAgainAndAgain(t *testing.T) {
	t.Parallel()
	disk := newDisk()
	// Small memtables, so that the store changes its log and writes tables all
	// the time.
	store := openOn(t, disk, articles.Options{MemTableSize: 64 << 10, CacheSize: 1 << 20})
	mustRecord(t, store, testArticle(0, "a"))
	var next atomic.Int64
	var mu sync.Mutex
	accepted := []int{0}
	count := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(accepted)
	}
	var stop atomic.Bool
	var working sync.WaitGroup
	for range 8 {
		working.Go(func() {
			for !stop.Load() {
				n := int(next.Add(1))
				err := store.Record(context.Background(), testArticle(n, "a"), nil)
				switch {
				case err == nil:
					mu.Lock()
					accepted = append(accepted, n)
					mu.Unlock()
				case errors.Is(err, syscall.ENOSPC):
					time.Sleep(time.Millisecond)
				default:
					t.Error(err)
					return
				}
			}
		})
	}
	var reads atomic.Int64
	working.Go(func() {
		for !stop.Load() {
			mu.Lock()
			n := accepted[len(accepted)*int(reads.Load())%997%len(accepted)]
			mu.Unlock()
			if _, err := store.Token(t.Context(), messageID(n)); err != nil {
				t.Errorf("read article %d: %v", n, err)
			}
			if _, err := store.GroupSummary(t.Context(), "a"); err != nil {
				t.Error(err)
			}
			reads.Add(1)
		}
	})
	for round := range 20 {
		disk.fill()
		waitForState(t, store, articles.Full)
		// The first of two may have begun before the disk was full, the second
		// has not. How long they take depends on the machine.
		for before, began := reads.Load(), time.Now(); reads.Load() < before+2; time.Sleep(time.Millisecond) {
			if time.Since(began) > 20*time.Second {
				t.Fatalf("round %d: no read ends while the disk is full", round)
			}
		}
		time.Sleep(time.Duration(round%4) * 10 * time.Millisecond)
		disk.heal()
		waitForState(t, store, articles.Running)
		for before, began := count(), time.Now(); count() < before+50; time.Sleep(time.Millisecond) {
			if time.Since(began) > 10*time.Second {
				t.Fatalf("round %d: filing does not go on", round)
			}
		}
	}
	stop.Store(true)
	if err := within(t, "the last filings", func() error { working.Wait(); return nil }); err != nil {
		t.Fatal(err)
	}
	for _, n := range accepted {
		if _, err := store.Token(t.Context(), messageID(n)); err != nil {
			t.Errorf("accepted article %d: %v", n, err)
		}
	}
	checkRules(t, store)
	t.Logf("%d articles, %d reads", len(accepted), reads.Load())
}

// Without a file descriptor for the next log, filings wait as they do for space.
// Whoever asks learns the reason.
func TestTooManyOpenFiles(t *testing.T) {
	t.Parallel()
	disk := newDisk()
	store := openOn(t, disk, articles.Options{MemTableSize: 64 << 10})
	disk.failOn("create", syscall.EMFILE)
	filed := 0
	filing := make(chan error, 1)
	go func() {
		for {
			if state, _ := store.State(); state == articles.Running {
				if err := store.Record(context.Background(), testArticle(filed, "a"), nil); err != nil {
					filing <- err
					return
				}
				filed++
			}
		}
	}()
	waitForState(t, store, articles.Full)
	if _, err := store.State(); !errors.Is(err, syscall.EMFILE) {
		t.Errorf("State: %v", err)
	}
	if err := within(t, "PruneHistory", func() error {
		_, err := store.PruneHistory(context.Background(), start.AddDate(0, 1, 0))
		return err
	}); !errors.Is(err, syscall.EMFILE) {
		t.Errorf("PruneHistory: %v", err)
	}
	if err := within(t, "Sync", func() error { return store.Sync(context.Background()) }); !errors.Is(err, syscall.EMFILE) {
		t.Errorf("Sync: %v", err)
	}
	disk.heal()
	waitForState(t, store, articles.Running)
	disk.failOn("create", syscall.EMFILE)
	waitForState(t, store, articles.Full)
	store.StopWaiting()
	if err := within(t, "the filing", func() error { return <-filing }); !errors.Is(err, syscall.EMFILE) {
		t.Errorf("the filing that waited: %v", err)
	}
	if err := within(t, "Close", func() error { return store.Close(context.Background()) }); !errors.Is(err, syscall.EMFILE) {
		t.Errorf("Close: %v", err)
	}
}

// gonn can be stopped while writes wait, and loses nothing it acknowledged.
func TestCloseOnAFullDisk(t *testing.T) {
	t.Parallel()
	mem := vfs.NewCrashableMem()
	disk := &testDisk{FS: mem}
	store := openOn(t, disk, articles.Options{})
	mustRecord(t, store, testArticle(1, "a"))
	disk.fill()
	waiting := make(chan error, 2)
	for n := range 2 {
		go func() { waiting <- store.Record(context.Background(), testArticle(2+n, "a"), nil) }()
	}
	waitForState(t, store, articles.Full)
	if err := within(t, "Close", func() error { return store.Close(context.Background()) }); !errors.Is(err, syscall.ENOSPC) {
		t.Errorf("Close: %v", err)
	}
	for range 2 {
		if err := within(t, "a waiting filing", func() error { return <-waiting }); err == nil {
			t.Error("a filing succeeded although the store was closed before it was written")
		}
	}
	if _, err := store.Token(t.Context(), messageID(1)); !errors.Is(err, articles.ErrClosed) {
		t.Errorf("Token after Close: %v", err)
	}
	store = openOn(t, mem.CrashClone(vfs.CrashCloneCfg{UnsyncedDataPercent: 100, RNG: rand.New(rand.NewPCG(1, 1))}), articles.Options{})
	if _, err := store.Token(t.Context(), messageID(1)); err != nil {
		t.Errorf("the acknowledged article: %v", err)
	}
	checkRules(t, store)
}

// A damaged block is an error for whoever reads it, and the state of the
// store says so. It does not end the process.
func TestDamagedTable(t *testing.T) {
	t.Parallel()
	disk := newDisk()
	store := openOn(t, disk, articles.Options{})
	for n := range 1000 { // More than the blocks that are read at the start.
		mustRecord(t, store, testArticle(n, "a"))
	}
	if err := store.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	store = openOn(t, disk, articles.Options{}) // This writes the table.
	disk.damaged.Store(true)
	if _, err := store.Token(t.Context(), messageID(500)); !permanent(err) {
		t.Errorf("Token from a damaged table: %v", err)
	}
	if state, err := store.State(); state != articles.Failed || !permanent(err) {
		t.Errorf("State = %v, %v", state, err)
	}
	if err := store.Record(t.Context(), testArticle(2000, "a"), nil); !permanent(err) {
		t.Error("a damaged store accepts articles")
	}
}

// The store holds the keys that withdraw readers' posts. A usual umask lets
// others read new files. It belongs to the process, so this is not parallel.
func TestOnlyTheOwnerReadsTheStore(t *testing.T) {
	defer syscall.Umask(syscall.Umask(0o022))
	path := filepath.Join(t.TempDir(), articles.Dirname)
	for round := range 2 { // The second time with files to reuse.
		store := openStore(t, path, articles.Options{MemTableSize: 64 << 10})
		for n := range 300 {
			mustRecord(t, store, testArticle(300*round+n, "a"))
		}
		// A table that is just being created gets its mode a moment later.
		if err := store.Close(context.Background()); err != nil {
			t.Fatal(err)
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			info, err := entry.Info()
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil || info.Mode().Perm() != 0o600 {
				t.Errorf("%s: %v, %v", entry.Name(), info.Mode(), err)
			}
		}
	}
}

func TestClosedStore(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), articles.Dirname)
	store := openStore(t, path, articles.Options{})
	mustRecord(t, store, testArticle(1, "a"))
	if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0o077 != 0 {
		t.Errorf("others can read the store: %v, %v", info.Mode(), err)
	}
	if _, err := articles.Open(t.Context(), path, articles.Options{}); err == nil {
		t.Error("the store was opened twice")
	}
	for range 2 {
		if err := store.Close(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	for what, err := range map[string]error{
		"Record": store.Record(t.Context(), testArticle(2, "a"), nil),
		"Sync":   store.Sync(t.Context()),
	} {
		if !errors.Is(err, articles.ErrClosed) {
			t.Errorf("%s after Close: %v", what, err)
		}
	}
	if _, err := store.GroupSummary(t.Context(), "a"); !errors.Is(err, articles.ErrClosed) {
		t.Errorf("GroupSummary after Close: %v", err)
	}
}

// TestConcurrentUse files, withdraws and syncs while readers check that each
// answer is consistent in itself.
func TestConcurrentUse(t *testing.T) {
	t.Parallel()
	store := openOn(t, newDisk(), articles.Options{MemTableSize: 256 << 10})
	const filings, filers = 6000, 32
	stop := make(chan struct{})
	var next, withdrawn atomic.Int64
	var filing, reading sync.WaitGroup
	for range filers {
		filing.Go(func() {
			for {
				n := int(next.Add(1))
				if n > filings {
					return
				}
				article := testArticle(n, "a", "b")
				// A new week begins every 500 articles.
				article.ArrivedAt = start.Add(time.Duration(n) * (week / 500))
				article.PostedAt = article.ArrivedAt
				results := make(chan error, 2)
				for range cap(results) { // Two peers send it.
					go func() {
						results <- store.Record(t.Context(), article, func(f articles.Filing) error {
							target := messageID(n - 40)
							if n%7 != 0 {
								return nil
							}
							if _, err := f.Token(target); err != nil {
								return nil // Not filed yet.
							}
							withdrawn.Add(1)
							return f.Withdraw(target)
						})
					}()
				}
				first, second := <-results, <-results
				if errors.Is(first, articles.ErrKnown) {
					first, second = second, first
				}
				if first != nil || !errors.Is(second, articles.ErrKnown) {
					t.Errorf("article %d, filed twice: %v and %v", n, first, second)
				}
				if known, err := store.KnownForOffer(t.Context(), article.MessageID, article.ArrivedAt); err != nil || !known {
					t.Errorf("article %d after its filing: known %v, %v", n, known, err)
				}
			}
		})
	}
	loop := func(read func() error) {
		reading.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				if err := read(); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	loop(func() error { return store.Sync(t.Context()) })
	for range 3 {
		loop(func() error {
			summary, err := store.GroupSummary(t.Context(), "a")
			if err != nil || summary.Count > summary.High || summary.Count > 0 && summary.First == 0 {
				return fmt.Errorf("GroupSummary = %+v, %v", summary, err)
			}
			page, err := store.GroupArticles(t.Context(), "a", summary.High-20, summary.High, 100)
			if err != nil {
				return err
			}
			for i, listed := range page {
				if i > 0 && listed.Number <= page[i-1].Number {
					return fmt.Errorf("number %d follows %d", listed.Number, page[i-1].Number)
				}
				if known, err := store.Known(t.Context(), listed.MessageID); err != nil || !known {
					return fmt.Errorf("%s is listed, and known %v, %v", listed.MessageID, known, err)
				}
				// It may have been withdrawn since, but never from one group only.
				article, err := store.IndexedArticle(t.Context(), listed.MessageID)
				if err != nil || len(article.Memberships) != 0 && len(article.Memberships) != 2 {
					return fmt.Errorf("IndexedArticle = %+v, %v", article, err)
				}
			}
			_, _, err = store.ArrivalsSince(t.Context(), start, 0, 50)
			return err
		})
	}
	filing.Wait()
	close(stop)
	reading.Wait()
	summary, err := store.GroupSummary(t.Context(), "b")
	if err != nil || summary.High != filings || summary.Count != filings-withdrawn.Load() {
		t.Errorf("GroupSummary = %+v, %v after %d filings and %d withdrawals", summary, err, filings, withdrawn.Load())
	}
	if bodies, _ := checkRules(t, store); bodies != filings {
		t.Errorf("%d bodies after %d filings", bodies, filings)
	}
}

// A disk that neither finishes a write nor fails it does not keep gonn from
// stopping.
func TestCloseGivesUp(t *testing.T) {
	t.Parallel()
	for _, op := range []string{"write", "sync"} {
		t.Run(op, func(t *testing.T) {
			t.Parallel()
			disk := newDisk()
			store := openOn(t, disk, articles.Options{})
			mustRecord(t, store, testArticle(1, "a"))
			hanging, release := make(chan struct{}, 100), make(chan struct{})
			defer close(release)
			hang := func(current string) error {
				if current == op {
					hanging <- struct{}{}
					<-release
				}
				return nil
			}
			disk.fault.Store(&hang)
			waiting := make(chan error, 1)
			go func() { waiting <- store.Record(context.Background(), testArticle(2, "a"), nil) }()
			if op == "write" {
				<-hanging
			} else if err := within(t, "the filing", func() error { return <-waiting }); err != nil {
				t.Error(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
			defer cancel()
			if err := within(t, "Close", func() error { return store.Close(ctx) }); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("Close: %v", err)
			}
			if op == "sync" {
				return
			}
			if err := within(t, "the waiting filing", func() error { return <-waiting }); !errors.Is(err, articles.ErrClosed) {
				t.Errorf("the waiting filing: %v", err)
			}
		})
	}
}

// Once gonn stops, nobody waits for space any more. What was acknowledged is
// there after the next start, and the filings that were given up are there as a
// whole or not at all.
func TestStopWaiting(t *testing.T) {
	t.Parallel()
	for _, full := range []string{"before", "after"} {
		t.Run(full, func(t *testing.T) {
			t.Parallel()
			mem := vfs.NewCrashableMem()
			disk := &testDisk{FS: mem}
			store := openOn(t, disk, articles.Options{})
			mustRecord(t, store, testArticle(1, "a"))
			if full == "after" {
				store.StopWaiting()
				// On a disk with space, filing goes on.
				mustRecord(t, store, testArticle(2, "a"))
			}
			disk.fill()
			waiting := make(chan error, 2)
			for n := range cap(waiting) {
				go func() { waiting <- store.Record(context.Background(), testArticle(3+n, "a"), nil) }()
			}
			if full == "before" {
				waitForState(t, store, articles.Full)
				store.StopWaiting()
			}
			for range cap(waiting) {
				if err := within(t, "a waiting filing", func() error { return <-waiting }); !errors.Is(err, syscall.ENOSPC) {
					t.Errorf("a filing that was given up: %v", err)
				}
			}
			// The store does not know what became of them, so it takes no more,
			// even if there is space again.
			disk.heal()
			waitForState(t, store, articles.Running)
			if err := within(t, "Record", func() error {
				return store.Record(context.Background(), testArticle(5, "a"), nil)
			}); !errors.Is(err, syscall.ENOSPC) {
				t.Errorf("Record after a filing was given up: %v", err)
			}
			if _, err := store.Token(t.Context(), messageID(1)); err != nil {
				t.Errorf("Token: %v", err)
			}
			if err := within(t, "Sync", func() error { return store.Sync(context.Background()) }); err != nil {
				t.Errorf("Sync: %v", err)
			}
			if err := within(t, "Close", func() error { return store.Close(context.Background()) }); !errors.Is(err, syscall.ENOSPC) {
				t.Errorf("Close: %v", err)
			}
			store = openOn(t, mem.CrashClone(vfs.CrashCloneCfg{UnsyncedDataPercent: 100, RNG: rand.New(rand.NewPCG(1, 1))}), articles.Options{})
			if _, err := store.Token(t.Context(), messageID(1)); err != nil {
				t.Errorf("the acknowledged article: %v", err)
			}
			checkRules(t, store)
		})
	}
}

// A start on a full disk waits, and says so.
func TestOpenOnAFullDisk(t *testing.T) {
	t.Parallel()
	disk := newDisk()
	var full atomic.Bool
	full.Store(true)
	var mu sync.Mutex
	var waits []bool
	options := articles.Options{Faults: articles.Faults{Write: func(string) error {
		if full.Load() {
			return syscall.ENOSPC
		}
		return nil
	}}, Waiting: func(why error) {
		mu.Lock()
		defer mu.Unlock()
		waits = append(waits, errors.Is(why, syscall.ENOSPC))
	}}
	said := func(want string) bool {
		mu.Lock()
		defer mu.Unlock()
		return fmt.Sprint(waits) == want
	}
	waitUntil := func(want string) {
		t.Helper()
		for began := time.Now(); !said(want); time.Sleep(time.Millisecond) {
			if time.Since(began) > 10*time.Second {
				t.Fatalf("told %v, want %s", waits, want)
			}
		}
	}

	ctx, cancel := context.WithCancel(t.Context())
	opened := make(chan error, 1)
	go func() {
		_, err := articles.OpenOn(ctx, disk, "stopped", options)
		opened <- err
	}()
	waitUntil("[true]")
	cancel()
	if err := within(t, "Open", func() error { return <-opened }); !errors.Is(err, context.Canceled) {
		t.Errorf("Open after the end of its context: %v", err)
	}

	waits = nil
	go func() {
		store, err := articles.OpenOn(t.Context(), disk, "store", options)
		if err == nil {
			err = store.Close(context.Background())
		}
		opened <- err
	}()
	waitUntil("[true]")
	full.Store(false)
	if err := within(t, "Open", func() error { return <-opened }); err != nil {
		t.Errorf("Open once there is space: %v", err)
	}
	if !said("[true false]") {
		t.Errorf("told %v, want once that it waits and once that it does not", waits)
	}
}
