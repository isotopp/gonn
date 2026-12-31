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
	may, _ := d.take(name, now)
	return may
}

// take also reports whether this is the first time in the day that the name may not come.
func (d *Daily) take(name string, now time.Time) (may, exceeded bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if day := now.UTC().Format(time.DateOnly); day != d.day {
		d.day, d.count = day, map[string]int{}
	}
	count, known := d.count[name]
	if count > d.Max || !known && len(d.count) >= maxDaily {
		return false, false
	}
	d.count[name]++ // At most to one more than Max.
	return count < d.Max, count == d.Max
}
