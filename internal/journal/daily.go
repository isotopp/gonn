package journal

import (
	"sync"
	"time"
)

const maxDaily = 10_000

// Daily counts for each name how often it came since the day began, in UTC. The zero value
// with a Max is ready to use. Past maxDaily names in a day, no other comes at all.
type Daily struct {
	// Max is how often a name may come.
	Max int

	mu    sync.Mutex
	day   string
	count map[string]int
}

// Take counts a name at the time now, and reports whether it may come once more.
func (d *Daily) Take(name string, now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if day := now.UTC().Format(time.DateOnly); day != d.day {
		d.day, d.count = day, map[string]int{}
	}
	if _, known := d.count[name]; d.count[name] >= d.Max || !known && len(d.count) >= maxDaily {
		return false
	}
	d.count[name]++
	return true
}
