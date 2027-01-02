// Package journal enters in the journal of the site what is not a command or a request of
// an admin: what gonn does by itself, what peers change, and who logs in, or tries to.
// Whoever has something to enter may hold any lock, and never waits for the store.
package journal

import (
	"context"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/isotopp/gonn/internal/metadata"
)

const (
	// waiting is how many entries wait for the store at most.
	waiting = 1000
	// writeTime is how long the store may take for one entry.
	writeTime = 10 * time.Second
	// stopTime is how long what waits at the end may take together.
	stopTime = 5 * time.Second
	// failuresInterval is how often the failed logins are written.
	failuresInterval = time.Minute
)

// Store keeps the journal.
type Store interface {
	AddJournalEntry(ctx context.Context, entry metadata.JournalEntry) error
}

// LoginStore also keeps the logins.
type LoginStore interface {
	Store
	PutFailedLogins(ctx context.Context, entries []*metadata.JournalEntry) error
	ForgetReaderLogins(ctx context.Context, name string) error
}

// Writer writes to the store, one thing after the other, in a goroutine of its own. A nil
// Writer enters nothing.
type Writer struct {
	store   LoginStore
	entries chan metadata.JournalEntry
	lost    atomic.Int64

	failures failures
	// logins counts those of readers and peers.
	logins, adminLogins Daily
	// gone wakes the goroutine for the readers that failures.gone has.
	gone chan struct{}
}

// New returns a Writer that keeps what it gets until Start. accounts returns those of names
// that are accounts of a service, as the log names it. It is called without a lock.
func New(store LoginStore, accounts func(service string, names []string) []string) *Writer {
	return &Writer{store: store, entries: make(chan metadata.JournalEntry, waiting), gone: make(chan struct{}, 1),
		failures: failures{now: time.Now, accounts: accounts}, logins: Daily{Max: maxLogins}, adminLogins: Daily{Max: maxAdminLogins}}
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
// Nobody may enter anything after that.
func (w *Writer) Start() (stop func()) {
	end, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(failuresInterval)
		defer ticker.Stop()
		for {
			select {
			case entry := <-w.entries:
				w.write(context.Background(), entry)
			case <-w.gone:
				w.forgetReaders(context.Background())
			case <-ticker.C:
				w.writeFailures(context.Background())
				w.forgetReaders(context.Background()) // Those that failed before.
			case <-end:
				ctx, cancel := context.WithTimeout(context.Background(), stopTime)
				defer cancel()
				w.writeWaiting(ctx)
				w.writeFailures(ctx)
				w.forgetReaders(ctx)
				return
			}
		}
	}()
	return func() {
		close(end)
		<-done
	}
}

func (w *Writer) writeWaiting(ctx context.Context) {
	for len(w.entries) > 0 {
		w.write(ctx, <-w.entries)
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
