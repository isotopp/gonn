package storage

import (
	"math"
	"slices"
	"time"

	"github.com/isotopp/gonn/internal/metrichistory"
)

// Keeps says how long a metabuf keeps articles, if they go on to come as in the last
// day: its size by what was written to it in that day.
type Keeps struct {
	// Days has two decimals, and is null if Why says why there is no number.
	Days *float64 `json:"days"`
	Why  KeepsWhy `json:"why,omitempty"`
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

type KeepsWhy string // Why Keeps has no number.

const (
	// KeepsNoHistory: gonn has not measured for a day, or not for most of the last one.
	KeepsNoHistory KeepsWhy = "no_history"
	// KeepsAdded: there is a day of history, but not of this metabuf.
	KeepsAdded KeepsWhy = "added"
	// KeepsIdle: nothing was written in the last day, so nothing is overwritten.
	KeepsIdle KeepsWhy = "idle"
	// KeepsNoBuffer: without an active buffer, it takes no articles.
	KeepsNoBuffer KeepsWhy = "no_active_buffer"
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

// MetabufFill is what EstimateKeeps needs of a metabuf as it is now.
type MetabufFill struct {
	Name string
	// Size is what articles in the active buffers can fill, and Used what they fill.
	Size, Used int64
	Retired    bool // Whether there are retired buffers.
}

// KeepsQuery is the question to the history of metrics for EstimateKeeps. It asks for a
// day more than what is measured, which shows whether there was a history before.
func KeepsQuery(metabufs []MetabufFill, now time.Time) metrichistory.Query {
	query := metrichistory.Query{From: now.Add(-2 * lastDay), To: now, Step: estimateStep}
	for _, metabuf := range metabufs {
		query.Series = append(query.Series, WrittenSeries(metabuf.Name), SizeSeries(metabuf.Name))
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

// EstimateKeeps returns Keeps for each of the metabufs. history is the answer to
// KeepsQuery for the same ones, or has no lines.
func EstimateKeeps(metabufs []MetabufFill, history metrichistory.Answer, now time.Time) []Keeps {
	keeps := make([]Keeps, len(metabufs))
	all := make([]measured, len(metabufs))
	var site measured
	if len(history.Lines) == 2*len(metabufs) {
		for i := range all {
			all[i] = measure(history.Lines[2*i].Points, history.Lines[2*i+1].Points, metabufs[i].Size, now)
			// A site gets the series with its first version that has them, all at once. So
			// one that is younger than another belongs to a metabuf that was added.
			site.steps, site.before = max(site.steps, all[i].steps), site.before || all[i].before
		}
	}
	for i := range metabufs {
		metabuf, past, k := metabufs[i], all[i], &keeps[i]
		k.Retired = metabuf.Retired
		k.Resized = past.resized
		if metabuf.Size == 0 {
			k.Why = KeepsNoBuffer
			continue
		}
		k.Filling = float64(metabuf.Used) < full*float64(metabuf.Size)
		if !site.before || site.steps < enoughSteps {
			k.Why = KeepsNoHistory
			continue
		}
		if !past.before || past.steps < site.steps-addedSteps {
			k.Why = KeepsAdded
			continue
		}
		k.WrittenBytes = new(int64(math.Round(past.perDay)))
		if *k.WrittenBytes == 0 {
			k.Why = KeepsIdle
			continue
		}
		k.Days = new(math.Round(100*float64(metabuf.Size)/past.perDay) / 100)
	}
	return keeps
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
