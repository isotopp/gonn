// Package metrichistory keeps a short history of gonn's metrics in a SQLite file
// of its own, for the charts of the web interfaces.
//
// Every minute it takes a sample of the readings that Options.Sample returns, and
// keeps a value for each minute for 48 hours, and one for each hour for 90 days.
// History.Read returns them.
//
// The file is a convenience. A crash can lose its last minutes, a damaged file is
// set aside and a new one begun, and an error is logged at most once an hour.
// Nobody waits for the goroutine that takes the samples but Stop. It takes a
// sample first and writes then, so it holds no lock of the daemon while it writes.
package metrichistory

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/isotopp/gonn/internal/latency"
)

// Filename is the name of the file in the storage directory.
const Filename = "metrics-history.sqlite"

// Kept is how long the history keeps a value.
const Kept = hoursKept * time.Hour

const (
	// minutesKept and hoursKept are how many values of a series there are.
	minutesKept = 48 * 60
	hoursKept   = 90 * 24
	// seriesLimit is how many series a sample has at most.
	seriesLimit = 1000
	// logInterval is how often an error that goes on is logged.
	logInterval = time.Hour
)

// ErrUnavailable is the error of a history that is switched off, or whose file
// cannot be opened. The log has the reason then.
var ErrUnavailable = errors.New("there is no history of metrics now")

// Kind says what the values of a series are, and what becomes of them when several
// are put together, as in an hour.
type Kind string

const (
	// Rate is how much a counter gained in a second. Several become their mean.
	Rate Kind = "rate"
	// Gauge is a value as it was. Of several, the last one stays.
	Gauge Kind = "gauge"
	// P99 is the 99th percentile of what a histogram gained, in the unit of the
	// histogram's name, which is seconds. Of several, the highest stays.
	P99 Kind = "p99"
)

// Series is what the history keeps values of.
type Series struct {
	// Name is the name in Prometheus with its labels, such as
	// gonn_articles_total{decision="accepted"}. The name of a histogram stands for
	// its p99. The series is the sum over a label of the metric that is left out.
	Name string
	Kind Kind
	// Peer is the peer that the series is about, and empty for one about the
	// site. Whoever shows a peer its own numbers must go by this.
	Peer string
}

// Reading is a series' state at the time of a sample.
type Reading struct {
	Name string
	Peer string
	Kind Kind
	// Needed is set for the readings of a peer that a warning looks at. The limit takes
	// the others first.
	Needed bool
	// Value is the total of a counter since the daemon started, for a Rate, or the
	// value of a Gauge.
	Value float64
	// Times is the histogram since the daemon started, for a P99.
	Times latency.Snapshot
}

// Options are what Start needs.
type Options struct {
	// Path is the file. It and its -wal and -shm files are made when the history
	// is switched on.
	Path string
	// Sample returns the readings of now.
	Sample func(context.Context) []Reading
	// Enabled is whether the history is on at the start.
	Enabled bool

	// Now is the clock, which says to which minute a sample belongs, and Elapsed a
	// time that only goes forward, for the rates. The zero values are the
	// computer's.
	Now     func() time.Time
	Elapsed func() time.Duration
	// Timer returns a channel that gets a value when the next sample is due, which by
	// the clock is after wait, and what ends it. The zero value is time.NewTimer. The
	// daemon sets the hook of a gonnfaults build through it.
	Timer func(wait time.Duration) (due <-chan time.Time, stop func())
	// Log is slog.Default() if nil.
	Log *slog.Logger
}

// History is the history of a site. Its methods may be called at any time.
type History struct {
	options Options
	// changed wakes the goroutine after a change of enabled.
	changed chan struct{}
	stop    func()

	mu      sync.Mutex
	enabled bool

	// The goroutine changes db and spoiled with the lock, and reads them without.
	// A reader holds the read lock as long as it uses db.
	files sync.RWMutex
	db    *sql.DB
	// spoiled is the damage that a reader found.
	spoiled error

	// The rest belongs to the goroutine.

	// known has the series of the file by name, and hour is the last one that was
	// written since the file was opened.
	known map[string]*known
	hour  int64
	// before are the readings of the last sample by name, and taken is when that
	// was, on the clock Elapsed. before is nil if there is none.
	before map[string]Reading
	taken  time.Duration
	// complained is when an error was last logged, on the same clock, and failing
	// says that it was, and that the history has not gone on since.
	complained time.Duration
	failing    bool
	// asideLogged is when a file set aside was last logged.
	asideLogged time.Duration
}

// Start returns the history and begins to take samples if it is enabled, until ctx
// ends or Stop is called.
func Start(ctx context.Context, options Options) *History {
	h := newHistory(options)
	h.enabled = options.Enabled
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer h.close()
		h.run(ctx)
	}()
	h.stop = func() {
		cancel()
		<-done
	}
	return h
}

func newHistory(options Options) *History {
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.Elapsed == nil {
		began := time.Now()
		options.Elapsed = func() time.Duration { return time.Since(began) }
	}
	if options.Timer == nil {
		options.Timer = func(wait time.Duration) (<-chan time.Time, func()) {
			timer := time.NewTimer(wait)
			return timer.C, func() { timer.Stop() }
		}
	}
	if options.Log == nil {
		options.Log = slog.Default()
	}
	return &History{options: options, changed: make(chan struct{}, 1)}
}

// Stop ends the samples and closes the file. It waits for a sample that is being
// taken.
func (h *History) Stop() { h.stop() }

// SetEnabled switches the history on or off, and does not wait for that. Off closes
// the file and leaves it there, so that the history goes on when it is on again.
func (h *History) SetEnabled(enabled bool) {
	h.mu.Lock()
	h.enabled = enabled
	h.mu.Unlock()
	select {
	case h.changed <- struct{}{}:
	default:
	}
}

func (h *History) on() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.enabled
}

func (h *History) run(ctx context.Context) {
	for {
		if !h.on() {
			h.close()
			h.before = nil
			select {
			case <-ctx.Done():
				return
			case <-h.changed:
			}
			continue
		}
		h.sample(ctx)
		next, stop := h.options.Timer(untilNext(h.options.Now()))
		for due := false; !due && h.on(); {
			select {
			case <-ctx.Done():
				stop()
				return
			case <-h.changed:
			case <-next:
				due = true
			}
		}
		stop()
	}
}

// untilNext is how long to wait for the next sample: until the middle of the next
// minute, so that a timer that is a little off gives no minute two samples and
// none to another.
func untilNext(now time.Time) time.Duration {
	return now.Truncate(time.Minute).Add(90 * time.Second).Sub(now)
}

// sample takes a sample and writes it. The first one after a start is only there to
// compare the next one with.
func (h *History) sample(ctx context.Context) {
	// The file comes first, so that it can be read soon after the start.
	openErr := h.open(ctx)
	at, taken, readings := h.options.Now(), h.options.Elapsed(), h.options.Sample(ctx)
	before, passed := h.before, taken-h.taken
	h.before, h.taken = make(map[string]Reading, len(readings)), taken
	for _, reading := range readings {
		h.before[reading.Name] = reading
	}
	err := openErr
	if err == nil && before != nil {
		err = h.write(ctx, at, values(before, within(readings, seriesLimit), passed))
	}
	switch {
	case ctx.Err() != nil:
	case err != nil:
		h.failed(err)
	case h.failing:
		h.failing = false
		h.options.Log.Info("the history of metrics goes on")
	}
}

// failed closes the file, which the next sample opens again, and logs the error
// unless one was logged within logInterval.
func (h *History) failed(err error) {
	h.close()
	if damaged(err) {
		// The next sample sets it aside.
		h.files.Lock()
		h.spoiled = err
		h.files.Unlock()
		return
	}
	if !h.due(&h.complained) {
		return
	}
	h.failing = true
	h.options.Log.Warn("the history of metrics cannot be written, gonn tries again", "file", h.options.Path, "error", err)
}

// due reports whether logged is at least logInterval ago, or zero, and sets it to now
// then.
func (h *History) due(logged *time.Duration) bool {
	now := h.options.Elapsed()
	if *logged != 0 && now-*logged < logInterval {
		return false
	}
	*logged = now
	return true
}

// within returns at most limit readings. The site's own come first, then those of all
// peers that are needed, since a peer that takes nothing is one to warn of, and then the
// rest of a peer or nothing of it. The peers with the most traffic since the start come
// first.
func within(readings []Reading, limit int) []Reading {
	if len(readings) <= limit {
		return readings
	}
	type peer struct {
		name         string
		traffic      float64
		needed, rest []Reading
	}
	var kept []Reading
	var all []*peer
	byName := map[string]*peer{}
	for _, reading := range readings {
		if reading.Peer == "" {
			kept = append(kept, reading)
			continue
		}
		p := byName[reading.Peer]
		if p == nil {
			p = &peer{name: reading.Peer}
			byName[p.name] = p
			all = append(all, p)
		}
		if reading.Needed {
			p.needed = append(p.needed, reading)
		} else {
			p.rest = append(p.rest, reading)
		}
		if reading.Kind == Rate {
			p.traffic += reading.Value
		}
	}
	slices.SortFunc(all, func(a, b *peer) int {
		return cmp.Or(cmp.Compare(b.traffic, a.traffic), cmp.Compare(a.name, b.name))
	})
	for _, part := range []func(*peer) []Reading{
		func(p *peer) []Reading { return p.needed },
		func(p *peer) []Reading { return p.rest },
	} {
		for _, p := range all {
			if len(kept)+len(part(p)) > limit {
				break
			}
			kept = append(kept, part(p)...)
		}
	}
	return kept[:min(len(kept), limit)]
}

// value is what a reading comes to.
type value struct {
	Reading
	value float64
}

// values compares the readings with those before, which are passed older. A counter
// or histogram that was not there before has no value, and neither has one that
// is lower now: it begins anew. So a restart is a gap and never a spike.
//
// A value stands for a whole minute, whoever adds up the values. The first one after a
// start comes after 30 to 90 seconds (untilNext), so its rate is by the minute too:
// then the sum is right.
func values(before map[string]Reading, readings []Reading, passed time.Duration) []value {
	if passed >= 30*time.Second && passed <= 90*time.Second {
		passed = time.Minute
	}
	var out []value
	for _, reading := range readings {
		old, compared := before[reading.Name]
		v, ok := reading.Value, reading.Kind == Gauge
		switch {
		case ok || !compared:
		case reading.Kind == Rate:
			v, ok = (reading.Value-old.Value)/passed.Seconds(), passed > 0 && reading.Value >= old.Value
		case reading.Kind == P99:
			var gained latency.Snapshot
			if gained, ok = reading.Times.Since(old.Times); ok {
				var p99 time.Duration
				p99, ok = gained.Quantile(0.99)
				v = p99.Seconds()
			}
		}
		if ok && !math.IsNaN(v) && !math.IsInf(v, 0) {
			out = append(out, value{reading, v})
		}
	}
	return out
}

// fold puts the values of a series together, in the order of their time.
type fold struct {
	sum, last, highest float64
	n                  int
}

func (f *fold) add(v float64) {
	if f.n == 0 || v > f.highest {
		f.highest = v
	}
	f.sum += v
	f.last = v
	f.n++
}

// of returns the value for the kind of the series.
func (f *fold) of(kind Kind) float64 {
	switch kind {
	case Rate:
		return f.sum / float64(f.n)
	case P99:
		return f.highest
	}
	return f.last
}
