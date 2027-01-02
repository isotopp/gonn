package latency_test

import (
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/latency"
)

func TestEmptyHistogram(t *testing.T) {
	var h latency.Histogram
	s := h.Snapshot()
	if s.Count != 0 || s.Sum != 0 {
		t.Fatalf("empty histogram has count %d, sum %s", s.Count, s.Sum)
	}
	if _, ok := s.Quantile(0.5); ok {
		t.Fatal("empty histogram reports a quantile")
	}
	if len(s.Buckets) != len(latency.Bounds) {
		t.Fatalf("snapshot has %d buckets, want %d", len(s.Buckets), len(latency.Bounds))
	}
}

func TestBucketsAreCumulative(t *testing.T) {
	var h latency.Histogram
	h.Observe(5 * time.Microsecond)  // first bucket
	h.Observe(10 * time.Microsecond) // a bound is inclusive
	h.Observe(3 * time.Millisecond)  // 5ms bucket
	h.Observe(2 * time.Minute)       // above every bound
	s := h.Snapshot()
	if s.Count != 4 {
		t.Fatalf("count %d, want 4", s.Count)
	}
	if want := 5*time.Microsecond + 10*time.Microsecond + 3*time.Millisecond + 2*time.Minute; s.Sum != want {
		t.Fatalf("sum %s, want %s", s.Sum, want)
	}
	for i, bound := range latency.Bounds {
		var want int64
		switch {
		case bound >= 5*time.Millisecond:
			want = 3
		case bound >= 10*time.Microsecond:
			want = 2
		}
		if s.Buckets[i] != want {
			t.Errorf("bucket le=%s holds %d, want %d", bound, s.Buckets[i], want)
		}
	}
}

func TestQuantileInterpolatesWithinBucket(t *testing.T) {
	var h latency.Histogram
	// 100 observations, all in the (1ms, 2ms] bucket.
	for range 100 {
		h.Observe(1500 * time.Microsecond)
	}
	s := h.Snapshot()
	for _, c := range []struct {
		q    float64
		want time.Duration
	}{{0.5, 1500 * time.Microsecond}, {0.99, 1990 * time.Microsecond}, {1, 2 * time.Millisecond}} {
		got, ok := s.Quantile(c.q)
		if !ok || got != c.want {
			t.Errorf("q%v = %s (%v), want %s", c.q, got, ok, c.want)
		}
	}
}

func TestQuantileSeparatesSlowTail(t *testing.T) {
	var h latency.Histogram
	for range 98 {
		h.Observe(150 * time.Microsecond)
	}
	h.Observe(40 * time.Millisecond)
	h.Observe(40 * time.Millisecond)
	s := h.Snapshot()
	p50, _ := s.Quantile(0.5)
	p99, _ := s.Quantile(0.99)
	if p50 <= 100*time.Microsecond || p50 > 200*time.Microsecond {
		t.Errorf("p50 = %s, want within (100µs, 200µs]", p50)
	}
	if p99 <= 20*time.Millisecond || p99 > 50*time.Millisecond {
		t.Errorf("p99 = %s, want within (20ms, 50ms]", p99)
	}
}

func TestQuantileAboveEveryBoundReportsLargestBound(t *testing.T) {
	var h latency.Histogram
	h.Observe(time.Hour)
	got, ok := h.Snapshot().Quantile(0.5)
	if !ok || got != latency.Bounds[len(latency.Bounds)-1] {
		t.Fatalf("q0.5 = %s, want the largest bound %s", got, latency.Bounds[len(latency.Bounds)-1])
	}
}

func TestConcurrentObserve(t *testing.T) {
	var h latency.Histogram
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 1000 {
				h.Observe(time.Millisecond)
			}
		})
	}
	wg.Wait()
	if s := h.Snapshot(); s.Count != 8000 || s.Sum != 8*time.Second {
		t.Fatalf("count %d, sum %s, want 8000 and 8s", s.Count, s.Sum)
	}
}

func TestObserveDoesNotAllocate(t *testing.T) {
	var h latency.Histogram
	if allocs := testing.AllocsPerRun(100, func() { h.Observe(time.Millisecond) }); allocs != 0 {
		t.Fatalf("Observe allocates %v times", allocs)
	}
}

// The difference of two readings has the quantiles of what came between them.
func TestSince(t *testing.T) {
	var h latency.Histogram
	for range 1000 {
		h.Observe(time.Second)
	}
	before := h.Snapshot()
	h.Observe(time.Millisecond)
	h.Observe(time.Minute)
	after := h.Snapshot()

	gained, ok := after.Since(before)
	if !ok || gained.Count != 2 || gained.Sum != time.Minute+time.Millisecond {
		t.Errorf("gained %d in %s, %v; want 2 in 1m0.001s", gained.Count, gained.Sum, ok)
	}
	if median, _ := gained.Quantile(0.5); median != time.Millisecond {
		t.Errorf("the median is %s, want 1ms", median)
	}
	if nothing, ok := after.Since(after); !ok || nothing.Count != 0 {
		t.Errorf("nothing came, but Since has %d, %v", nothing.Count, ok)
	}
	if _, ok := before.Since(after); ok {
		t.Error("Since takes a later reading for an earlier one")
	}
}
