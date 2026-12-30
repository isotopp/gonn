// Package latency records how long operations take in a fixed-bucket
// histogram, for the Prometheus histograms and the p50 and p99 in
// `gonn stats`. Recording is atomic and does not allocate, so it can sit on
// the per-article path.
package latency

import (
	"math"
	"sync/atomic"
	"time"
)

// Bounds are the upper bounds of the buckets, inclusive, in a 1-2-5 series
// from 10µs to 50s. A last, unbounded bucket holds anything slower.
var Bounds = [...]time.Duration{
	10 * time.Microsecond, 20 * time.Microsecond, 50 * time.Microsecond,
	100 * time.Microsecond, 200 * time.Microsecond, 500 * time.Microsecond,
	time.Millisecond, 2 * time.Millisecond, 5 * time.Millisecond,
	10 * time.Millisecond, 20 * time.Millisecond, 50 * time.Millisecond,
	100 * time.Millisecond, 200 * time.Millisecond, 500 * time.Millisecond,
	time.Second, 2 * time.Second, 5 * time.Second,
	10 * time.Second, 20 * time.Second, 50 * time.Second,
}

const buckets = len(Bounds)

// Histogram counts durations by bucket. The zero value is ready to use.
type Histogram struct {
	counts [buckets + 1]atomic.Int64
	sum    atomic.Int64
}

// Observe records one duration.
func (h *Histogram) Observe(d time.Duration) {
	i := 0
	for i < buckets && d > Bounds[i] {
		i++
	}
	h.counts[i].Add(1)
	h.sum.Add(int64(d))
}

// Snapshot is one reading of a histogram. Concurrent observations may be
// half counted in it, which a monitoring reading can live with.
type Snapshot struct {
	// Buckets holds the cumulative count of observations at or below each
	// of Bounds, as Prometheus expects.
	Buckets [buckets]int64
	Count   int64
	Sum     time.Duration
}

func (h *Histogram) Snapshot() Snapshot {
	s := Snapshot{Sum: time.Duration(h.sum.Load())}
	for i := range buckets {
		s.Count += h.counts[i].Load()
		s.Buckets[i] = s.Count
	}
	s.Count += h.counts[buckets].Load()
	return s
}

// Since returns what was observed after before, an earlier reading of the same
// histogram. ok is false if before is not that, because it has more.
func (s Snapshot) Since(before Snapshot) (gained Snapshot, ok bool) {
	gained = Snapshot{Count: s.Count - before.Count, Sum: s.Sum - before.Sum}
	last := int64(0)
	for i := range s.Buckets {
		gained.Buckets[i] = s.Buckets[i] - before.Buckets[i]
		if gained.Buckets[i] < last {
			return Snapshot{}, false
		}
		last = gained.Buckets[i]
	}
	return gained, gained.Count >= last
}

// Quantile estimates the q-quantile, 0 ≤ q ≤ 1, by linear interpolation
// within its bucket, as Prometheus's histogram_quantile does. A quantile in
// the unbounded bucket is reported as the largest bound. ok is false when
// nothing was observed.
func (s Snapshot) Quantile(q float64) (d time.Duration, ok bool) {
	if s.Count == 0 {
		return 0, false
	}
	rank := q * float64(s.Count)
	var below int64
	var lower time.Duration
	for i, cumulative := range s.Buckets {
		if float64(cumulative) >= rank && cumulative > below {
			within := float64(cumulative - below)
			fraction := (rank - float64(below)) / within
			// Rounded, since processors differ in the last bit, and a cut would make a nanosecond of it.
			return lower + time.Duration(math.Round(fraction*float64(Bounds[i]-lower))), true
		}
		below, lower = cumulative, Bounds[i]
	}
	return Bounds[buckets-1], true
}
