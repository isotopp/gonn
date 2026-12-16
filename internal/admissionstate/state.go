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
	// DiskFull follows a filing that failed for lack of space.
	// Each article still tries its own commit, and the first that
	// succeeds returns the state to Running.
	DiskFull
	// LowSpace pauses admission while a filesystem holding a store is
	// below the free-space threshold. The sync round sets and clears it.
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
}

// Tracker holds the admission state. Filing reads it with one atomic
// load; the changes are rare and run under its lock. Each change is
// logged once.
type Tracker struct {
	logger *slog.Logger
	state  atomic.Int32

	mu     sync.Mutex
	reason string
	failed map[string]error
}

// New returns a running Tracker that logs its changes to logger, or to
// the default logger when it is nil.
func New(logger *slog.Logger) *Tracker {
	if logger == nil {
		logger = slog.Default()
	}
	return &Tracker{logger: logger, failed: make(map[string]error)}
}

// State returns the current state.
func (t *Tracker) State() State {
	return State(t.state.Load())
}

// Admits reports whether offers and posts are taken: while running, and
// while the disk is full, so that the next commit can find space again.
func (t *Tracker) Admits() bool {
	state := t.State()
	return state == Running || state == DiskFull
}

// WritesMetadata reports whether expiry and the control messages may write
// the article store and the metadata database: in every state but Failed.
func (t *Tracker) WritesMetadata() bool {
	return t.State() != Failed
}

// ArticleWrite records the outcome of a commit to the article store that files
// an article or remembers a rejected one. A success after a temporary failure
// returns the state to Running. A temporary failure sets DiskFull, and a
// permanent one Failed. Other errors change nothing. A success costs one
// atomic load.
func (t *Tracker) ArticleWrite(err error) {
	if err == nil {
		if t.State() == DiskFull {
			t.change(DiskFull, Running, "", nil)
		}
		return
	}
	switch Classify(err) {
	case Temporary:
		if t.State() == Running {
			t.change(Running, DiskFull, "article store out of space: "+err.Error(), err)
		}
	case Permanent:
		t.StoreFailed(ArticlesStore, err)
	}
}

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
	from := t.State()
	if from == Failed {
		return
	}
	t.state.Store(int32(Failed))
	t.reason = reason
	t.logger.Error("admission state changed", "state", Failed, "reason", t.reason, "from", from, "store", store, "error", err)
}

// SetLowSpace pauses admission for lack of free space, giving the reason,
// unless the state is Failed. A later call while paused only updates the
// reason. The daemon's free-space check calls it after each sync round.
func (t *Tracker) SetLowSpace(reason string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch from := t.State(); from {
	case Failed:
		return
	case LowSpace:
		t.reason = reason
	default:
		t.state.Store(int32(LowSpace))
		t.reason = reason
		t.logger.Warn("admission state changed", "state", LowSpace, "reason", reason, "from", from)
	}
}

// ClearLowSpace ends a pause for lack of free space, logging the reason
// it ended; in any other state it does nothing. The reason is not kept:
// a running site has none.
func (t *Tracker) ClearLowSpace(reason string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.State() != LowSpace {
		return
	}
	t.state.Store(int32(Running))
	t.reason = ""
	t.logger.Info("admission state changed", "state", Running, "reason", reason, "from", LowSpace)
}

// change moves the state from one value to another, if it still has the
// first, and logs the change once.
func (t *Tracker) change(from, to State, reason string, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.State() != from {
		return
	}
	t.state.Store(int32(to))
	t.reason = reason
	level := slog.LevelInfo
	attrs := []any{"state", to, "from", from}
	if err != nil {
		level = slog.LevelWarn
		attrs = []any{"state", to, "reason", reason, "from", from, "error", err}
	}
	t.logger.Log(context.Background(), level, "admission state changed", attrs...)
}

// Snapshot returns the state, its reason and the failed stores.
func (t *Tracker) Snapshot() Snapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	snapshot := Snapshot{State: t.State(), Reason: t.reason}
	for store, err := range t.failed {
		snapshot.Failed = append(snapshot.Failed, FailedStore{Store: store, Err: err})
	}
	slices.SortFunc(snapshot.Failed, func(a, b FailedStore) int { return strings.Compare(a.Store, b.Store) })
	return snapshot
}

// ExpiryWrite records the errors of an expiry run's writes to the article
// store. A permanent one sets Failed, as in ArticleWrite. A temporary
// one changes nothing: expiry frees space, and the next filing commit
// finds out whether there is any. err may join the errors of several
// steps, and expiry also reads the cycbuffs, so an errno alone does not
// count: only the errors that the store itself calls permanent do, and those
// that carry an SQLite result code.
func (t *Tracker) ExpiryWrite(err error) {
	for _, failure := range storeErrors(err) {
		if Classify(failure) == Permanent {
			t.StoreFailed(ArticlesStore, failure)
			return
		}
	}
}
