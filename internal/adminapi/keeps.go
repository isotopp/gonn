package adminapi

import (
	"math"
	"slices"
	"time"

	"gonn/internal/metrichistory"
	"gonn/internal/storage"
)

// keeps says how long a metabuf keeps articles, if they go on to come as in the last
// day: its size by what was written to it in that day.
type keeps struct {
	// Days has two decimals, and is null if Why says why there is no number.
	Days *float64 `json:"days"`
	Why  keepsWhy `json:"why,omitempty"`
	// WrittenBytes is what was written in the last day, or null if that is not known.
	WrittenBytes *int64 `json:"written_bytes"`
	// Filling is set if the active buffers have room that no article has used yet. What
	// is in them is then younger than Days, and nothing goes.
	Filling bool `json:"filling"`
	// Resized is set if the size was another one within the last day.
	Resized bool `json:"resized"`
	// Retired is set if there are retired buffers. Days does not count them, since they
	// only empty.
	Retired bool `json:"retired"`
}

type keepsWhy string

const (
	// whyNoHistory: gonn has not measured for a day, or not for most of the last one.
	whyNoHistory keepsWhy = "no_history"
	// whyAdded: there is a day of history, but not of this metabuf.
	whyAdded keepsWhy = "added"
	// whyIdle: nothing was written in the last day, so nothing is overwritten.
	whyIdle keepsWhy = "idle"
	// whyNoBuffer: without an active buffer, it takes no articles.
	whyNoBuffer keepsWhy = "no_active_buffer"
)

const (
	// estimateStep is how much time a value of the history stands for here.
	estimateStep = 10 * time.Minute
	// lastDay is the time that is measured, and enoughSteps how much of it must be
	// known. gonn may have been off for some hours, but not for a night, which would
	// make the day look busier than it was.
	lastDay     = 24 * time.Hour
	enoughSteps = int(20 * time.Hour / estimateStep)
	// addedSteps is how many values fewer than others a metabuf may have that was
	// there all the time.
	addedSteps = 2
	// full is the part of the size that is in use once a metabuf has gone round. Each
	// buffer has less than an article of free room at the end of its first turn.
	full = 0.95
)

// estimateQuery asks for a day more than what is measured, which shows whether there was
// a history before.
func estimateQuery(metabufs []metabufState, now time.Time) metrichistory.Query {
	query := metrichistory.Query{From: now.Add(-2 * lastDay), To: now, Step: estimateStep}
	for _, metabuf := range metabufs {
		query.Series = append(query.Series, storage.WrittenSeries(metabuf.Name), storage.SizeSeries(metabuf.Name))
	}
	return query
}

// measured is what the history has of a metabuf.
type measured struct {
	steps   int     // In the last day.
	perDay  float64 // The mean of the last day.
	before  bool    // Whether there is something older.
	resized bool
}

// estimate fills in Keeps. history has the lines of estimateQuery, or none.
func estimate(metabufs []metabufState, history metrichistory.Answer, now time.Time) {
	all := make([]measured, len(metabufs))
	var site measured
	if len(history.Lines) == 2*len(metabufs) {
		for i := range all {
			all[i] = measure(history.Lines[2*i].Points, history.Lines[2*i+1].Points, metabufs[i].SizeBytes, now)
			// A site gets the series with its first version that has them, all at once. So
			// one that is younger than another belongs to a metabuf that was added.
			site.steps, site.before = max(site.steps, all[i].steps), site.before || all[i].before
		}
	}
	for i := range metabufs {
		metabuf, past := &metabufs[i], all[i]
		k := &metabuf.Keeps
		k.Retired = slices.ContainsFunc(metabuf.Buffers, func(b bufferState) bool { return b.State == "retired" })
		k.Resized = past.resized
		if metabuf.SizeBytes == 0 {
			k.Why = whyNoBuffer
			continue
		}
		k.Filling = float64(metabuf.UsedBytes) < full*float64(metabuf.SizeBytes)
		if !site.before || site.steps < enoughSteps {
			k.Why = whyNoHistory
			continue
		}
		if !past.before || past.steps < site.steps-addedSteps {
			k.Why = whyAdded
			continue
		}
		k.WrittenBytes = new(int64(math.Round(past.perDay)))
		if *k.WrittenBytes == 0 {
			k.Why = whyIdle
			continue
		}
		k.Days = new(math.Round(100*float64(metabuf.SizeBytes)/past.perDay) / 100)
	}
}

func measure(written, sizes []metrichistory.Point, size int64, now time.Time) measured {
	// The step that the day begins in belongs to the time before.
	begin := now.Add(-lastDay)
	var m measured
	for _, point := range written {
		if point.Time.Before(begin) {
			m.before = true
			continue
		}
		m.steps++
		m.perDay += point.Value
	}
	if m.steps > 0 {
		m.perDay *= lastDay.Seconds() / float64(m.steps)
	}
	m.resized = slices.ContainsFunc(sizes, func(point metrichistory.Point) bool {
		return !point.Time.Before(begin) && math.Abs(point.Value-float64(size)) > 0.5
	})
	return m
}
