package attention

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/isotopp/gonn/internal/metrichistory"
)

const (
	// interval is how old a list may be. Until then everybody gets the same one.
	interval = 5 * time.Second
	// historyWait is how long the history may take to answer. With the waits of what
	// Look asks, the overview has an answer after 4 seconds, and gives up after 5.
	historyWait = time.Second
)

// Sources are what a Watch asks.
type Sources struct {
	// Context ends when gonn stops. The list is made with it, and not with the
	// context of who asks, since others may wait for the same list.
	Context context.Context
	// Look returns the state of the site. It holds no lock when it returns. A source
	// that hangs must give up after a while, with an error in the State.
	Look func(context.Context) State
	// Read is History.Read. It is called after Look has returned.
	Read func(context.Context, metrichistory.Query) (metrichistory.Answer, error)
}

// Watch makes the list for all who ask. It looks at the site when somebody asks and
// the last list is older than interval, and never by itself. Its lock is held only for
// a moment, and never while it looks.
type Watch struct {
	sources Sources

	mu sync.Mutex
	// last is the list that was made last, or that is being made now. It is nil if
	// there is none.
	last *round
	// logged has the failures that were logged and have not ended. Only who makes a
	// list uses it.
	logged map[Failure]bool
}

// round is one look at the site. done is closed when the rest is set.
type round struct {
	done chan struct{}
	list List
	err  error
	at   time.Time
}

// NewWatch returns a Watch, which has not looked yet.
func NewWatch(sources Sources) *Watch { return &Watch{sources: sources} }

// List returns what needs attention, as it was at most interval ago. The first who asks
// after that makes the list, also if ctx ends meanwhile, and the others wait for
// it. There is an error only if gonn stops, or if ctx ends for one who waits.
func (w *Watch) List(ctx context.Context) (List, error) {
	w.mu.Lock()
	current := w.last
	if current == nil || current.old() {
		current = &round{done: make(chan struct{})}
		w.last = current
		w.mu.Unlock()
		w.make(current)
		return current.list, current.err
	}
	w.mu.Unlock()
	select {
	case <-current.done:
		return current.list, current.err
	case <-ctx.Done():
		return List{}, ctx.Err()
	}
}

// old reports whether the round is over, and too long ago.
func (r *round) old() bool {
	select {
	case <-r.done:
		return time.Since(r.at) >= interval
	default:
		return false
	}
}

func (w *Watch) make(r *round) {
	defer close(r.done)
	ctx := w.sources.Context
	state := w.sources.Look(ctx)
	reading, cancel := context.WithTimeout(ctx, historyWait)
	defer cancel()
	history, historyErr := w.sources.Read(reading, Query(state))
	r.at = time.Now()
	if r.err = ctx.Err(); r.err != nil {
		return // What failed did so because gonn stops.
	}
	r.list = Find(state, history, historyErr)
	w.log(state.failures(historyErr))
}

// log logs each failure once until it ends, since browsers ask all the time.
func (w *Watch) log(failures []Failure) {
	logged := map[Failure]bool{}
	for _, failure := range failures {
		key := Failure{Name: failure.Name, Peer: failure.Peer}
		logged[key] = true
		if !w.logged[key] {
			slog.Warn("cannot tell all that needs attention", "item", failure.Name, "peer", failure.Peer, "error", failure.Err)
		}
	}
	w.logged = logged
}
