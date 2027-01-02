package syncround_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/syncround"
)

// never is an interval no test waits for, so only Kick, SyncNow and Close
// start rounds.
const never = time.Hour

// journal records the order in which fake stores sync, across stores.
type journal struct {
	mu    sync.Mutex
	names []string
}

func (j *journal) add(name string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.names = append(j.names, name)
}

func (j *journal) list() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return slices.Clone(j.names)
}

// fakeStore is changed until a sync succeeds. A test can make its syncs
// fail, or hold each sync until the test releases it.
type fakeStore struct {
	name    string
	journal *journal

	mu      sync.Mutex
	changed bool
	// always keeps the store changed after a sync, like a busy cycbuff.
	always bool
	syncs  int
	// fail, when set, gives the error of the n-th sync, counted from 1.
	fail func(n int) error
	// entered and release, set by hold, hold each sync: the store signals
	// entered once it is inside Sync, then waits for release.
	entered  chan struct{}
	release  chan struct{}
	freeOnce sync.Once
}

// hold makes each sync of s wait for a value on s.release, or for free.
func hold(s *fakeStore) *fakeStore {
	s.entered = make(chan struct{}, 16)
	s.release = make(chan struct{})
	return s
}

// free lets every sync of a held store through from now on.
func (s *fakeStore) free() { s.freeOnce.Do(func() { close(s.release) }) }

func newStore(name string, j *journal) *fakeStore {
	return &fakeStore{name: name, journal: j, changed: true}
}

func (s *fakeStore) Name() string { return s.name }

func (s *fakeStore) Changed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changed || s.always
}

func (s *fakeStore) Sync(ctx context.Context) error {
	if s.entered != nil {
		select {
		case s.entered <- struct{}{}:
		default:
		}
		<-s.release
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.syncs++
	if s.journal != nil {
		s.journal.add(s.name)
	}
	if s.fail != nil {
		if err := s.fail(s.syncs); err != nil {
			return err
		}
	}
	s.changed = false
	return nil
}

func (s *fakeStore) touch() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.changed = true
}

func (s *fakeStore) syncCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.syncs
}

// fixed is a group whose stores never change.
func fixed(stores ...*fakeStore) syncround.Group {
	list := make([]syncround.Store, len(stores))
	for i, s := range stores {
		list[i] = s
	}
	return func() []syncround.Store { return list }
}

func start(t *testing.T, cfg syncround.Config) *syncround.Runner {
	t.Helper()
	r := syncround.Start(cfg)
	t.Cleanup(func() {
		// A failed test may have left a store held, and Close would wait
		// for it forever.
		if !t.Failed() {
			_ = r.Close()
		}
	})
	return r
}

// eventually waits until cond holds, failing the test after a few seconds.
// It waits for a state, it does not assert one by sleeping.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func receive[T any](t *testing.T, what string, c <-chan T) T {
	t.Helper()
	select {
	case v := <-c:
		return v
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
		var zero T
		return zero
	}
}

func TestRoundSyncsGroupsInOrder(t *testing.T) {
	j := &journal{}
	r := start(t, syncround.Config{
		Interval: never,
		Groups: []syncround.Group{
			fixed(newStore("buffer-a", j), newStore("buffer-b", j)),
			fixed(newStore("metadata", j)),
			fixed(newStore("queue-x", j), newStore("queue-y", j)),
		},
	})
	if err := r.SyncNow(context.Background()); err != nil {
		t.Fatalf("SyncNow: %v", err)
	}
	want := []string{"buffer-a", "buffer-b", "metadata", "queue-x", "queue-y"}
	if got := j.list(); !slices.Equal(got, want) {
		t.Fatalf("sync order %v, want %v", got, want)
	}
	st := r.Stats()
	if st.Rounds != 1 {
		t.Fatalf("Stats().Rounds = %d, want 1", st.Rounds)
	}
	if st.Durations.Count != 1 {
		t.Fatalf("round duration histogram has %d observations, want 1", st.Durations.Count)
	}
}

func TestUnchangedStoresAreSkipped(t *testing.T) {
	j := &journal{}
	busy, idle := newStore("busy", j), newStore("idle", j)
	idle.changed = false
	r := start(t, syncround.Config{Interval: never, Groups: []syncround.Group{fixed(busy, idle)}})

	if err := r.SyncNow(context.Background()); err != nil {
		t.Fatalf("SyncNow: %v", err)
	}
	if busy.syncCount() != 1 || idle.syncCount() != 0 {
		t.Fatalf("first round: busy synced %d times, idle %d, want 1 and 0", busy.syncCount(), idle.syncCount())
	}
	// A second round with nothing changed syncs nothing, but still counts.
	if err := r.SyncNow(context.Background()); err != nil {
		t.Fatalf("SyncNow: %v", err)
	}
	if busy.syncCount() != 1 || idle.syncCount() != 0 {
		t.Fatalf("idle round: busy synced %d times, idle %d, want 1 and 0", busy.syncCount(), idle.syncCount())
	}
	if got := r.Stats().Rounds; got != 2 {
		t.Fatalf("Stats().Rounds = %d, want 2", got)
	}
}

func TestGroupIsReadAtTheStartOfEachRound(t *testing.T) {
	j := &journal{}
	var mu sync.Mutex
	queues := []syncround.Store{newStore("queue-x", j)}
	group := func() []syncround.Store {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(queues)
	}
	r := start(t, syncround.Config{Interval: never, Groups: []syncround.Group{group}})

	if err := r.SyncNow(context.Background()); err != nil {
		t.Fatalf("SyncNow: %v", err)
	}
	added := newStore("queue-y", j)
	mu.Lock()
	queues = append(queues, added)
	mu.Unlock()
	if err := r.SyncNow(context.Background()); err != nil {
		t.Fatalf("SyncNow: %v", err)
	}
	if added.syncCount() != 1 {
		t.Fatalf("store added between rounds synced %d times, want 1", added.syncCount())
	}
	if got, want := j.list(), []string{"queue-x", "queue-y"}; !slices.Equal(got, want) {
		t.Fatalf("syncs %v, want %v", got, want)
	}
}

func TestKickStartsARoundBeforeTheTick(t *testing.T) {
	s := hold(newStore("buffer", nil))
	s.free()
	r := start(t, syncround.Config{Interval: never, Groups: []syncround.Group{fixed(s)}})

	r.Kick()
	receive(t, "the kicked round to sync the store", s.entered)
	eventually(t, "the kicked round to finish", func() bool { return r.Stats().Rounds == 1 })
}

func TestTickerStartsRounds(t *testing.T) {
	s := hold(newStore("buffer", nil))
	s.always = true
	s.free()
	start(t, syncround.Config{Interval: 5 * time.Millisecond, Groups: []syncround.Group{fixed(s)}})

	receive(t, "a ticked round to sync the store", s.entered)
	receive(t, "a second ticked round to sync the store", s.entered)
}

func TestKickDoesNotBlockWhileARoundRuns(t *testing.T) {
	s := hold(newStore("buffer", nil))
	s.always = true
	r := start(t, syncround.Config{Interval: never, Groups: []syncround.Group{fixed(s)}})

	r.Kick()
	receive(t, "the kicked round to sync the store", s.entered)
	// The round is held inside Sync. More kicks must return at once and
	// fold into one further round.
	for range 100 {
		r.Kick()
	}
	s.release <- struct{}{}
	receive(t, "the round after the kicks to sync the store", s.entered)
	s.release <- struct{}{}
	eventually(t, "two rounds", func() bool { return r.Stats().Rounds == 2 })
	s.free()
	if err := r.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := r.Stats().Rounds; got != 3 {
		t.Fatalf("Stats().Rounds = %d after Close, want 3: the kicks during a round started only one more", got)
	}
}

func TestSyncNowCallersShareTheNextRound(t *testing.T) {
	errSecond := errors.New("second round failed")
	s := hold(newStore("metadata", nil))
	s.always = true
	s.fail = func(n int) error {
		if n == 2 {
			return errSecond
		}
		return nil
	}
	r := start(t, syncround.Config{Interval: never, Groups: []syncround.Group{fixed(s)}})

	first := make(chan error, 1)
	go func() { first <- r.SyncNow(context.Background()) }()
	receive(t, "the first round to sync the store", s.entered)

	// The first round is held. These callers arrive after it started, so
	// they must all wait for the second round, and share it.
	const callers = 5
	later := make(chan error, callers)
	for range callers {
		go func() { later <- r.SyncNow(context.Background()) }()
	}
	eventually(t, "the callers to wait", func() bool { return r.Stats().Waiting == callers })

	s.release <- struct{}{}
	if err := receive(t, "the first caller", first); err != nil {
		t.Fatalf("first SyncNow: %v, want the first round's nil", err)
	}
	receive(t, "the second round to sync the store", s.entered)
	s.release <- struct{}{}
	for range callers {
		if err := receive(t, "a later caller", later); !errors.Is(err, errSecond) {
			t.Fatalf("later SyncNow: %v, want the second round's error", err)
		}
	}
	if got := r.Stats().Rounds; got != 2 {
		t.Fatalf("Stats().Rounds = %d, want 2: the later callers shared one round", got)
	}
	s.free()
}

func TestSyncNowGivesUpWhenItsContextEnds(t *testing.T) {
	s := hold(newStore("metadata", nil))
	r := start(t, syncround.Config{Interval: never, Groups: []syncround.Group{fixed(s)}})

	r.Kick()
	receive(t, "the kicked round to sync the store", s.entered)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.SyncNow(ctx) }()
	eventually(t, "the caller to wait", func() bool { return r.Stats().Waiting == 1 })
	cancel()
	if err := receive(t, "the cancelled caller", done); !errors.Is(err, context.Canceled) {
		t.Fatalf("SyncNow with a cancelled context: %v, want context.Canceled", err)
	}
	if got := r.Stats().Waiting; got != 0 {
		t.Fatalf("Stats().Waiting = %d after the caller gave up, want 0", got)
	}
	s.free()
}

func TestFailingStoreIsReportedAndTheRoundGoesOn(t *testing.T) {
	errDisk := errors.New("input/output error")
	j := &journal{}
	bad := newStore("buffer-a", j)
	bad.fail = func(int) error { return errDisk }
	good, meta := newStore("buffer-b", j), newStore("metadata", j)

	type failure struct {
		name string
		err  error
	}
	var mu sync.Mutex
	var failures []failure
	r := start(t, syncround.Config{
		Interval: never,
		Groups:   []syncround.Group{fixed(bad, good), fixed(meta)},
		OnFailure: func(name string, err error) {
			mu.Lock()
			defer mu.Unlock()
			failures = append(failures, failure{name, err})
		},
	})

	err := r.SyncNow(context.Background())
	if !errors.Is(err, errDisk) {
		t.Fatalf("SyncNow: %v, want the failing store's error", err)
	}
	var se *syncround.StoreError
	if !errors.As(err, &se) || se.Name != "buffer-a" {
		t.Fatalf("SyncNow: %v, want a StoreError naming buffer-a", err)
	}
	if got, want := j.list(), []string{"buffer-a", "buffer-b", "metadata"}; !slices.Equal(got, want) {
		t.Fatalf("syncs %v, want %v: the round goes on after a failure", got, want)
	}
	mu.Lock()
	got := slices.Clone(failures)
	mu.Unlock()
	if len(got) != 1 || got[0].name != "buffer-a" || !errors.Is(got[0].err, errDisk) {
		t.Fatalf("failures reported %v, want one for buffer-a", got)
	}
	st := r.Stats()
	if len(st.Failures) != 1 || !errors.Is(st.Failures["buffer-a"], errDisk) {
		t.Fatalf("Stats().Failures = %v, want buffer-a's error only", st.Failures)
	}

	// The failed store stays changed, so the next round tries it again.
	// When that succeeds, the last round has no failures.
	bad.fail = nil
	if err := r.SyncNow(context.Background()); err != nil {
		t.Fatalf("SyncNow after recovery: %v", err)
	}
	if st := r.Stats(); len(st.Failures) != 0 {
		t.Fatalf("Stats().Failures = %v after a clean round, want none", st.Failures)
	}
}

func TestRoundErrorJoinsEveryFailure(t *testing.T) {
	errA, errB := errors.New("a failed"), errors.New("b failed")
	a, b := newStore("a", nil), newStore("b", nil)
	a.fail = func(int) error { return errA }
	b.fail = func(int) error { return errB }
	r := start(t, syncround.Config{Interval: never, Groups: []syncround.Group{fixed(a), fixed(b)}})

	err := r.SyncNow(context.Background())
	if !errors.Is(err, errA) || !errors.Is(err, errB) {
		t.Fatalf("SyncNow: %v, want both stores' errors", err)
	}
	if got := fmt.Sprint(err); got != "sync a: a failed\nsync b: b failed" {
		t.Fatalf("SyncNow error text %q", got)
	}
}

func TestCloseRunsAFinalRound(t *testing.T) {
	s := newStore("buffer", nil)
	r := syncround.Start(syncround.Config{Interval: never, Groups: []syncround.Group{fixed(s)}})

	if err := r.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if s.syncCount() != 1 {
		t.Fatalf("store synced %d times by Close, want 1", s.syncCount())
	}
	s.touch()
	if err := r.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if s.syncCount() != 1 {
		t.Fatalf("store synced %d times after a second Close, want 1", s.syncCount())
	}
	if err := r.SyncNow(context.Background()); !errors.Is(err, syncround.ErrClosed) {
		t.Fatalf("SyncNow after Close: %v, want ErrClosed", err)
	}
	r.Kick() // must not block or panic
	if got := r.Stats().Rounds; got != 1 {
		t.Fatalf("Stats().Rounds = %d, want 1", got)
	}
}

func TestCloseReturnsTheFinalRoundError(t *testing.T) {
	errDisk := errors.New("read-only file system")
	s := newStore("queue", nil)
	s.fail = func(int) error { return errDisk }
	r := syncround.Start(syncround.Config{Interval: never, Groups: []syncround.Group{fixed(s)}})
	if err := r.Close(); !errors.Is(err, errDisk) {
		t.Fatalf("Close: %v, want the final round's error", err)
	}
}

func TestSyncNowWaitingDuringCloseSharesTheFinalRound(t *testing.T) {
	s := hold(newStore("metadata", nil))
	r := syncround.Start(syncround.Config{Interval: never, Groups: []syncround.Group{fixed(s)}})

	r.Kick()
	receive(t, "the kicked round to sync the store", s.entered)
	waiting := make(chan error, 1)
	go func() { waiting <- r.SyncNow(context.Background()) }()
	eventually(t, "the caller to wait", func() bool { return r.Stats().Waiting == 1 })
	closed := make(chan error, 1)
	go func() { closed <- r.Close() }()

	s.free()
	if err := receive(t, "Close", closed); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := receive(t, "the waiting caller", waiting); err != nil {
		t.Fatalf("SyncNow waiting during Close: %v, want nil", err)
	}
}

func TestAfterRoundRunsAfterEveryRoundEvenWithNothingToSync(t *testing.T) {
	j := &journal{}
	s := newStore("buffer", j)
	r := syncround.Start(syncround.Config{
		Interval: never,
		Groups:   []syncround.Group{fixed(s)},
		// The daemon's free-space check: it must run in idle rounds too.
		AfterRound: func() { j.add("after") },
	})

	r.Kick()
	eventually(t, "the kicked round and its AfterRound", func() bool { return len(j.list()) == 2 })
	// Nothing changed since: the round syncs nothing, AfterRound still runs.
	if err := r.SyncNow(context.Background()); err != nil {
		t.Fatalf("SyncNow: %v", err)
	}
	eventually(t, "AfterRound of the idle round", func() bool { return len(j.list()) == 3 })
	if err := r.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	want := []string{"buffer", "after", "after", "after"}
	if got := j.list(); !slices.Equal(got, want) {
		t.Fatalf("journal %v, want %v: AfterRound after each round's syncs, the final round's included", got, want)
	}
}

// A sync that takes long is reported once while it runs, by the name of its store, and
// the round is overdue meanwhile. A quick one is not reported.
func TestASyncThatTakesLongIsReportedOnce(t *testing.T) {
	t.Parallel()
	j := &journal{}
	quick, held := newStore("quick", j), hold(newStore("held", j))
	slow := make(chan string, 16)
	runner := start(t, syncround.Config{
		Interval: never, Groups: []syncround.Group{fixed(quick, held)},
		SlowAfter: 50 * time.Millisecond, OnSlow: func(name string) { slow <- name },
	})
	t.Cleanup(held.free)
	for run := range 2 {
		quick.touch()
		held.touch()
		runner.Kick()
		receive(t, "the sync", held.entered)
		if name := receive(t, "the report", slow); name != "held" {
			t.Errorf("run %d: %s takes long; want held", run, name)
		}
		if stats := runner.Stats(); stats.Rounds != int64(run) || stats.Overdue < 50*time.Millisecond {
			t.Errorf("run %d, while the sync hangs: %d rounds, overdue for %s", run, stats.Rounds, stats.Overdue)
		}
		time.Sleep(120 * time.Millisecond)
		held.release <- struct{}{}
		eventually(t, "the end of the round", func() bool { return runner.Stats().Rounds == int64(run)+1 })
		if overdue := runner.Stats().Overdue; overdue != 0 {
			t.Errorf("run %d: overdue for %s after the round", run, overdue)
		}
	}
	if len(slow) != 0 {
		t.Errorf("reported again: %s", <-slow)
	}
}

// Rounds an hour apart are not late in between. One that hangs is, from its start.
func TestARoundIsOverdueFromWhenItWasDue(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		runner := syncround.Start(syncround.Config{Interval: time.Hour, Groups: []syncround.Group{func() []syncround.Store {
			<-release
			return nil
		}}})
		expect := func(when string, want time.Duration) {
			t.Helper()
			synctest.Wait()
			if got := runner.Stats().Overdue; got != want {
				t.Errorf("%s: overdue for %s; want %s", when, got, want)
			}
		}
		time.Sleep(59 * time.Minute)
		expect("before the first round", 0)
		time.Sleep(6 * time.Minute)
		expect("while the first round hangs", 5*time.Minute)
		release <- struct{}{}
		expect("after it", 0)
		time.Sleep(54 * time.Minute)
		expect("before the second round", 0)
		time.Sleep(3 * time.Minute)
		expect("while the second round hangs", 2*time.Minute)
		close(release)
		if err := runner.Close(); err != nil {
			t.Error(err)
		}
	})
}
