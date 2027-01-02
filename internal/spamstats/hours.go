package spamstats

import (
	"context"
	"time"

	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/spamfilter"
)

// day and week are numbers of hours.
const (
	day  = 24
	week = 7 * day
)

// Recent are the hits of the last day and of the last week. Both have the hour that
// runs now and the full hours before it, 24 and 168 in all.
type Recent struct {
	Day  int64 `json:"last_day"`
	Week int64 `json:"last_week"`
	// DroppedDay and DroppedWeek are those among them whose action is to drop. The
	// others were only reported.
	DroppedDay  int64 `json:"dropped_last_day"`
	DroppedWeek int64 `json:"dropped_last_week"`
}

// hours has the hits of each hour of the last week. An hour takes the place of the
// one a week before it.
type hours [week]bucket

// bucket has the hits of an hour, how many of them drop the article, and how many are
// stored. An hour is counted from the beginning of 1970.
type bucket struct{ hour, hits, dropped, saved int64 }

func hourOf(at time.Time) int64 { return at.Unix() / 3600 }

func (h *hours) at(hour int64) *bucket { return &h[uint64(hour)%week] }

func (h *hours) add(hour int64, action spamfilter.Mode) {
	b := h.at(hour)
	if b.hour != hour {
		*b = bucket{hour: hour}
	}
	b.hits++
	if action == spamfilter.Drop {
		b.dropped++
	}
}

// Recent returns the latest hits of each check and of the rules (spamfilter.ByRule).
// now is the time.
func (s *Stats) Recent(now time.Time) map[spamfilter.Check]Recent {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := map[spamfilter.Check]Recent{}
	last := hourOf(now)
	for name, check := range s.checks {
		var recent Recent
		for _, b := range check.hours {
			if b.hour > last || b.hour <= last-week {
				continue
			}
			recent.Week += b.hits
			recent.DroppedWeek += b.dropped
			if b.hour > last-day {
				recent.Day += b.hits
				recent.DroppedDay += b.dropped
			}
		}
		list[name] = recent
	}
	return list
}

// Save writes the hours that have changed since the last call. What it could not
// write it tries again the next time. now is the time.
func (s *Stats) Save(ctx context.Context, now time.Time) error {
	if s.store == nil {
		return nil
	}
	s.saving.Lock()
	defer s.saving.Unlock()
	last := hourOf(now)
	changed := s.unsaved(last)
	if len(changed) == 0 {
		return nil
	}
	if err := s.store.ChangeSpamHours(ctx, changed, last-week+1, last); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, hour := range changed {
		if b := s.checks[spamfilter.Check(hour.Check)].hours.at(hour.Hour); b.hour == hour.Hour {
			b.saved = hour.Hits
		}
	}
	return nil
}

func (s *Stats) unsaved(last int64) (changed []metadata.SpamHour) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for name, check := range s.checks {
		for _, b := range check.hours {
			if b.hits != b.saved && b.hour > last-week && b.hour <= last {
				changed = append(changed, metadata.SpamHour{Check: string(name), Hour: b.hour, Hits: b.hits, Dropped: b.dropped})
			}
		}
	}
	return changed
}
