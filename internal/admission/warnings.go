package admission

import (
	"sync"
	"time"
)

// everyMinute lets a warning through at most once a minute, since a flood must
// not fill the log. The zero value lets the first one through.
type everyMinute struct {
	mu   sync.Mutex
	last time.Time
}

// due reports whether the warning is to be logged now, and counts it if so.
func (e *everyMinute) due(now time.Time) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.last.IsZero() && now.Sub(e.last) < time.Minute {
		return false
	}
	e.last = now
	return true
}
