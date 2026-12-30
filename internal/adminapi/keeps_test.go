package adminapi

import (
	"math"
	"testing"
	"time"

	"gonn/internal/metrichistory"
	"gonn/internal/storage"
)

const gib = 1 << 30

// ring is a metabuf with a size and what is used of it.
func ring(name string, size, used int64, states ...string) metabufState {
	m := metabufState{MetabufStats: storage.MetabufStats{Name: name}, SizeBytes: size, UsedBytes: used}
	for _, state := range append(states, "active") {
		m.Buffers = append(m.Buffers, bufferState{BufferStats: storage.BufferStats{State: state}})
	}
	return m
}

// past is what the history has of a metabuf: for each time between two hours ago, the
// bytes in a day and the size.
type past struct {
	from, to     float64 // Hours ago.
	perDay, size float64
}

func historyOf(now time.Time, metabufs ...[]past) metrichistory.Answer {
	answer := metrichistory.Answer{Step: estimateStep}
	for _, parts := range metabufs {
		var written, size metrichistory.Line
		for _, part := range parts {
			ago := func(hours float64) time.Time {
				return now.Add(-time.Duration(hours * float64(time.Hour))).Truncate(estimateStep)
			}
			for at := ago(part.from); at.Before(ago(part.to)); at = at.Add(estimateStep) {
				written.Points = append(written.Points, metrichistory.Point{Time: at, Value: part.perDay / 86400})
				size.Points = append(size.Points, metrichistory.Point{Time: at, Value: part.size})
			}
		}
		answer.Lines = append(answer.Lines, written, size)
	}
	return answer
}

func TestHowLongAMetabufKeepsArticles(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.December, 30, 12, 34, 56, 0, time.UTC)
	const size = 100 * gib
	steady := []past{{48, 0, 10 * gib, size}}
	for name, c := range map[string]struct {
		metabuf  metabufState
		past     []past
		none     bool // Without the other metabuf, which has all of the past.
		days     float64
		why      keepsWhy
		flags    [3]bool // Filling, resized, retired.
		measured bool
	}{
		"steady":             {metabuf: ring("a", size, size), past: steady, days: 10, measured: true},
		"nearly full":        {metabuf: ring("a", size, size-gib), past: steady, days: 10, measured: true},
		"filling":            {metabuf: ring("a", size, 30*gib), past: steady, days: 10, flags: [3]bool{0: true}, measured: true},
		"less than a day":    {metabuf: ring("a", size, size), past: []past{{48, 0, 400 * gib, size}}, days: 0.25, measured: true},
		"only the last day":  {metabuf: ring("a", size, size), past: []past{{48, 24.2, 90 * gib, size}, {24.2, 0, 5 * gib, size}}, days: 20, measured: true},
		"busy half a day":    {metabuf: ring("a", size, size), past: []past{{48, 12, 0, size}, {12, 0, 20 * gib, size}}, days: 10, measured: true},
		"a buffer more":      {metabuf: ring("a", 2*size, size), past: []past{{48, 3, 10 * gib, size}, {3, 0, 10 * gib, 2 * size}}, days: 20, flags: [3]bool{true, true}, measured: true},
		"a buffer more, old": {metabuf: ring("a", 2*size, 2*size), past: []past{{48, 25, 10 * gib, size}, {25, 0, 10 * gib, 2 * size}}, days: 20, measured: true},
		"a buffer less":      {metabuf: ring("a", size, size, "retired"), past: []past{{48, 3, 10 * gib, 2 * size}, {3, 0, 10 * gib, size}}, days: 10, flags: [3]bool{1: true, 2: true}, measured: true},
		"still emptying":     {metabuf: ring("a", size, size, "retired"), past: steady, days: 10, flags: [3]bool{2: true}, measured: true},
		"gonn was off":       {metabuf: ring("a", size, size), past: []past{{48, 13, 10 * gib, size}, {10, 0, 10 * gib, size}}, none: true, days: 10, measured: true},

		"idle":           {metabuf: ring("a", size, gib), past: []past{{48, 25, 10 * gib, size}, {25, 0, 0, size}}, why: whyIdle, flags: [3]bool{0: true}, measured: true},
		"added":          {metabuf: ring("a", size, gib), past: []past{{3, 0, 10 * gib, size}}, why: whyAdded, flags: [3]bool{0: true}},
		"added just now": {metabuf: ring("a", size, 0), why: whyAdded, flags: [3]bool{0: true}},
		"made again":     {metabuf: ring("a", size, gib), past: []past{{48, 30, 10 * gib, size}, {3, 0, 10 * gib, size}}, why: whyAdded, flags: [3]bool{0: true}},
		"no buffer":      {metabuf: metabufState{}, past: []past{{48, 0, 0, 0}}, why: whyNoBuffer},

		"new site":          {metabuf: ring("a", size, 0), past: []past{{23, 0, 10 * gib, size}}, none: true, why: whyNoHistory, flags: [3]bool{0: true}},
		"off for a night":   {metabuf: ring("a", size, size), past: []past{{48, 15, 10 * gib, size}, {10, 0, 10 * gib, size}}, none: true, why: whyNoHistory},
		"no history at all": {metabuf: ring("a", size, size), none: true, why: whyNoHistory},
	} {
		metabufs, lines := []metabufState{c.metabuf}, [][]past{c.past}
		if !c.none {
			metabufs, lines = append(metabufs, ring("other", size, size)), append(lines, steady)
		}
		estimate(metabufs, historyOf(now, lines...), now)
		got := metabufs[0].Keeps
		days := 0.0
		if got.Days != nil {
			days = *got.Days
		}
		if math.Abs(days-c.days) > 0.02*c.days || got.Why != c.why || [3]bool{got.Filling, got.Resized, got.Retired} != c.flags || (got.WrittenBytes != nil) != c.measured {
			t.Errorf("%s: %.3f days, %+v; want %g", name, days, got, c.days)
		}
	}

	// The history is off.
	metabufs := []metabufState{ring("a", size, size)}
	estimate(metabufs, metrichistory.Answer{}, now)
	if got := metabufs[0].Keeps; got.Why != whyNoHistory || got.Days != nil {
		t.Errorf("without a history: %+v", got)
	}
}
