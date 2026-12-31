package admissionstate

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

// State is the site's admission state.
type State int32

const (
	// Running takes articles.
	Running State = iota
	// DiskFull pauses admission while the article store has no space for an
	// article, or cannot open a file because too many are open. The reason says
	// which. It follows the state of the store.
	DiskFull
	// LowSpace pauses admission while a filesystem holding a store is
	// below the free-space threshold. The sync round sets and clears it.
	// DiskFull hides it.
	LowSpace
	// Failed follows a permanent failure of the article store or of the
	// metadata database. Only a restart clears it.
	Failed
)

// States lists every state, in the order of their values.
var States = []State{Running, DiskFull, LowSpace, Failed}

func (s State) String() string {
	switch s {
	case Running:
		return "running"
	case DiskFull:
		return "disk_full"
	case LowSpace:
		return "low_space"
	case Failed:
		return "failed"
	default:
		return "unknown"
	}
}

// FailedStore is a store that failed permanently, with its first error.
type FailedStore struct {
	Store string
	Err   error
}

// Snapshot is the state, why the site is in it, and every store that
// failed permanently since the start, sorted by name. The reason is empty
// while running.
type Snapshot struct {
	State  State
	Reason string
	Failed []FailedStore
	// Free is what the filesystem with the least free space has while the state is
	// LowSpace, and Enough what each must have for admission to go on.
	Free, Enough uint64
}

// Tracker holds the admission state. The state of the article store is read
// whenever the admission state is, and after each sync round, so that a change
// is noticed also when nobody asks. Each change of the admission state is
// logged once.
type Tracker struct {
	logger *slog.Logger
	// articles returns why the article store takes no articles, or nil if it
	// does. It is nil if no store is followed.
	articles func() error

	state atomic.Int32
	// full is whether the article store lacked space or files when it was last
	// read. It changes only under mu.
	full atomic.Bool

	mu         sync.Mutex
	failed     map[string]error
	failReason string // of the first failure that stops admission
	fullReason string
	fullEnds   string // the reason for the return from DiskFull
	low        string // why admission pauses for low space, empty if it does not
	free       uint64 // Free and Enough of the Snapshot, while low is set.
	enough     uint64
}

// New returns a running Tracker that logs its changes to logger, or to
// the default logger when it is nil.
func New(logger *slog.Logger) *Tracker {
	if logger == nil {
		logger = slog.Default()
	}
	return &Tracker{logger: logger, failed: make(map[string]error)}
}

// FollowArticles makes the state follow the article store. why returns nil
// while the store takes articles, an error that Classify finds temporary while
// it waits for space or files, and a permanent one once it has failed. It is called for
// every offer, so it must be cheap and must not block. Call FollowArticles
// before the Tracker is shared.
func (t *Tracker) FollowArticles(why func() error) { t.articles = why }

// Update reads the state of the article store. The methods that return the
// state or depend on it do so too. The sync round calls it, so that a change is
// logged also when nothing is offered.
func (t *Tracker) Update() {
	if t.articles == nil || t.articles() == nil && !t.full.Load() {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	// Again, because another call may have seen a newer state meanwhile.
	err := t.articles()
	switch kind := Classify(err); {
	case kind == Permanent:
		t.fail(ArticlesStore, err)
	case kind == Temporary:
		// The reason can change meanwhile, which is not logged.
		t.full.Store(true)
		t.fullReason, t.fullEnds = "out of space: "+err.Error(), "the article store has space again"
		if LacksFiles(err) {
			t.fullReason, t.fullEnds = err.Error(), "the article store can open files again"
		}
		t.change("", "error", err)
	case err == nil && t.full.Load():
		t.full.Store(false)
		t.change(t.fullEnds)
	}
}

// State returns the current state.
func (t *Tracker) State() State {
	t.Update()
	return State(t.state.Load())
}

// Admits reports whether offers and posts are taken: only while running.
func (t *Tracker) Admits() bool { return t.State() == Running }

// WritesStores reports whether expiry and the control messages may write to
// the article store and the metadata database: in every state but Failed.
func (t *Tracker) WritesStores() bool { return t.State() != Failed }

// ControlWrite records the outcome of a write to the metadata database, which
// holds the control messages and the creation times of groups. A permanent
// failure sets Failed. A temporary one changes nothing, because articles are
// filed elsewhere.
func (t *Tracker) ControlWrite(err error) {
	if Classify(err) == Permanent {
		t.StoreFailed(MetadataStore, err)
	}
}

// StoreFailed records a permanent failure of the named store: a failed
// sync, or a write that Classify finds permanent. The first error of
// each store is kept. A failure of the article store or of the metadata
// database sets Failed, which lasts until a restart. The first of the two
// gives the reason. Any other store leaves the state alone, and its failure is
// the caller's to log.
func (t *Tracker) StoreFailed(store string, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.fail(store, err)
}

// fail is StoreFailed under the lock.
func (t *Tracker) fail(store string, err error) {
	if _, known := t.failed[store]; known {
		return
	}
	t.failed[store] = err
	reason := ""
	switch store {
	case ArticlesStore:
		reason = "article store failed"
	case MetadataStore:
		reason = "metadata database failed"
	default:
		return
	}
	if t.failReason == "" {
		t.failReason = reason
		t.change("", "store", store, "error", err)
	}
}

// SetLowSpace pauses admission for lack of free space, giving the reason,
// unless the state is Failed or DiskFull. A later call while paused only
// updates the reason. The daemon's free-space check calls it after each sync
// round.
func (t *Tracker) SetLowSpace(reason string, free, enough uint64) {
	t.Update() // A disk that has filled up at once is logged only as full.
	t.mu.Lock()
	defer t.mu.Unlock()
	t.low, t.free, t.enough = reason, free, enough
	t.change("")
}

// ClearLowSpace ends a pause for lack of free space, logging the reason
// it ended; without one it does nothing. The reason is not kept:
// a running site has none.
func (t *Tracker) ClearLowSpace(reason string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.low != "" {
		t.low = ""
		t.change(reason)
	}
}

// change sets the state to the most severe one that applies, and logs it with
// attrs if it is another. ended is the reason for the return to Running. The
// caller holds the lock.
func (t *Tracker) change(ended string, attrs ...any) {
	from, to, level := t.current(), Running, slog.LevelInfo
	switch {
	case t.failReason != "":
		to, level = Failed, slog.LevelError
	case t.full.Load():
		to, level = DiskFull, slog.LevelWarn
	case t.low != "":
		to, level = LowSpace, slog.LevelWarn
	}
	if to == from {
		return
	}
	t.state.Store(int32(to))
	reason := t.reason()
	if to == Running {
		reason = ended
	}
	attrs = append([]any{"state", to, "reason", reason, "from", from}, attrs...)
	t.logger.Log(context.Background(), level, "admission state changed", attrs...)
}

func (t *Tracker) current() State { return State(t.state.Load()) }

// reason returns why the site is in its state, empty while running.
func (t *Tracker) reason() string {
	switch t.current() {
	case Failed:
		return t.failReason
	case DiskFull:
		return t.fullReason
	case LowSpace:
		return t.low
	default:
		return ""
	}
}

// Snapshot returns the state, its reason and the failed stores.
func (t *Tracker) Snapshot() Snapshot {
	t.Update()
	t.mu.Lock()
	defer t.mu.Unlock()
	snapshot := Snapshot{State: t.current(), Reason: t.reason()}
	if snapshot.State == LowSpace {
		snapshot.Free, snapshot.Enough = t.free, t.enough
	}
	for store, err := range t.failed {
		snapshot.Failed = append(snapshot.Failed, FailedStore{Store: store, Err: err})
	}
	slices.SortFunc(snapshot.Failed, func(a, b FailedStore) int { return strings.Compare(a.Store, b.Store) })
	return snapshot
}
