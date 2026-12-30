// Package journal enters in the journal of the site what is not a command or a request of
// an admin: what gonn does by itself, and what peers change. Whoever does it may hold any
// lock, and never waits for the store.
package journal

import (
	"context"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"gonn/internal/metadata"
)

const (
	// waiting is how many entries wait for the store at most.
	waiting = 1000
	// writeTime is how long the store may take for one entry.
	writeTime = 10 * time.Second
	// stopTime is how long the entries that wait at the end may take together.
	stopTime = 5 * time.Second
)

// Store keeps the journal.
type Store interface {
	AddJournalEntry(ctx context.Context, entry metadata.JournalEntry) error
}

// Writer enters things one after the other, in a goroutine of its own. A nil Writer enters
// nothing.
type Writer struct {
	store   Store
	entries chan metadata.JournalEntry
	lost    atomic.Int64
}

// New returns a Writer that keeps entries until Start.
func New(store Store) *Writer {
	return &Writer{store: store, entries: make(chan metadata.JournalEntry, waiting)}
}

// Enter hands an entry to the Writer. It never waits: if too many wait already, the entry
// is lost, and the log says how many were. An entry without a time gets that of now.
func (w *Writer) Enter(entry metadata.JournalEntry) {
	if w == nil {
		return
	}
	if entry.At.IsZero() {
		entry.At = time.Now()
	}
	// Some name what a stranger chose.
	entry.Error = strings.ToValidUTF8(entry.Error, "?")
	select {
	case w.entries <- entry:
	default:
		w.lost.Add(1)
	}
}

// Start begins to write. The function that it returns writes what still waits, and ends.
// Nobody may call Enter after that.
func (w *Writer) Start() (stop func()) {
	end, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case entry := <-w.entries:
				w.write(context.Background(), entry)
			case <-end:
				ctx, cancel := context.WithTimeout(context.Background(), stopTime)
				defer cancel()
				for len(w.entries) > 0 {
					w.write(ctx, <-w.entries)
				}
				return
			}
		}
	}()
	return func() {
		close(end)
		<-done
	}
}

func (w *Writer) write(ctx context.Context, entry metadata.JournalEntry) {
	ctx, cancel := context.WithTimeout(ctx, writeTime)
	defer cancel()
	if err := w.store.AddJournalEntry(ctx, entry); err != nil {
		slog.Warn("write the journal of changes", "action", entry.Action, "error", err)
	}
	if lost := w.lost.Swap(0); lost > 0 {
		slog.Warn("entries of the journal are lost, too many came at once", "count", lost)
	}
}
