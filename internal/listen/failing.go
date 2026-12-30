package listen

import (
	"log/slog"
	"net"
	"sync/atomic"
	"time"
)

// RetryAfter is how long to wait after an accept that failed. The usual reason is that
// too many files are open, which does not end at once.
const RetryAfter = 100 * time.Millisecond

// Failures counts the accepts that failed on the listeners of a service. The zero value
// is ready to use.
type Failures struct{ count atomic.Int64 }

// Count is how many there were since the start.
func (f *Failures) Count() int64 { return f.count.Load() }

// Watch returns the watch over the accepts of one listener. One goroutine may use it.
func (f *Failures) Watch(service string, listener net.Listener) *Watch {
	return &Watch{failures: f, service: service, listener: listener}
}

// Watch logs the first accept of a listener that fails, and the first that works again.
type Watch struct {
	failures *Failures
	service  string
	listener net.Listener
	failing  bool
}

// Failed is for an accept that failed, though the listener is open.
func (w *Watch) Failed(err error) {
	w.failures.count.Add(1)
	if !w.failing {
		w.failing = true
		slog.Warn("cannot accept connections", "service", w.service, "address", w.listener.Addr().String(), "error", err)
	}
}

// Worked is for one that did not fail.
func (w *Watch) Worked() {
	if w.failing {
		w.failing = false
		slog.Info("connections are accepted again", "service", w.service, "address", w.listener.Addr().String())
	}
}
