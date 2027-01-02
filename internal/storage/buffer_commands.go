package storage

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/sitefile"
)

// The buffer lifecycle commands below are the storage.buffer control actions.
// Those that change storage step by step hold the Manager's lock meanwhile, but
// not while they wait for filings or clear a buffer. Each takes the command's
// arguments and returns its output.

// shutGate keeps filings out of the cycbuff named by the only argument, and
// returns it once those that had begun have ended. The caller opens the gate
// again, and does not hold the Manager's lock when it calls shutGate.
//
// On a full disk a filing may not end until there is space. Then shutGate gives
// up, and says why.
func (m *Manager) shutGate(ctx context.Context, args []string) (buffer *Buffer, open func(), err error) {
	buffer, err = m.findBuffer(args)
	if err != nil {
		return nil, nil, err
	}
	open, err = buffer.filings.Shut(ctx, func() error {
		_, err := m.history.State()
		return err
	})
	if err != nil {
		return nil, nil, &control.Refusal{
			Words: fmt.Sprintf("buffer %s is unchanged, because articles being filed in it cannot be finished", args[0]), Cause: err,
		}
	}
	// It may have been removed before the gate was shut.
	if m.Active().Buffers[args[0]] != buffer {
		open()
		return nil, nil, fmt.Errorf("unknown buffer %q", args[0])
	}
	return buffer, open, nil
}

// visitRetained counts the articles in a buffer that can still be read, and calls visit
// for each. It calls looked, if that is not nil, for every reference to the buffer.
func (m *Manager) visitRetained(ctx context.Context, buffer *Buffer, visit func(articles.BufferReference), looked func()) (int, error) {
	count := 0
	err := m.history.VisitBufferReferences(ctx, buffer.ID(), func(ref articles.BufferReference) error {
		if looked != nil {
			looked()
		}
		if ref.Unavailable {
			return nil
		}
		available, err := buffer.Available(ref.Token)
		if err == nil && available {
			count++
			if visit != nil {
				visit(ref)
			}
		}
		return err
	})
	return count, err
}

// RetireBuffer takes a cycbuff out of its metabuf's rotation. When it was
// the current member, the next active member becomes current before the
// command returns.
func (m *Manager) RetireBuffer(ctx context.Context, args []string) (string, error) {
	buffer, open, err := m.shutGate(ctx, args)
	if err != nil {
		return "", err
	}
	defer open()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.syncing {
		return "", errSyncing
	}
	name := args[0]
	if err := m.retire(ctx, name, buffer); err != nil {
		return "", err
	}
	return fmt.Sprintf("retired buffer %s\n", name), nil
}

// DrainBuffer expires every article in a cycbuff, then removes the cycbuffs
// marked for automatic removal that have become ready.
func (m *Manager) DrainBuffer(ctx context.Context, args []string) (string, error) {
	count, err := m.clearBuffer(ctx, args)
	if err != nil {
		return "", err
	}
	out := fmt.Sprintf("expired %d article(s) in buffer %s\n", count, args[0])
	for _, name := range m.RemoveMarkedBuffers(ctx) {
		out += fmt.Sprintf("removed buffer %s\n", name)
	}
	return out, nil
}

// clearBuffer holds no lock but the shut gate, which also keeps the buffer from
// being removed. With many articles it takes long, and only filings to this
// buffer wait for it.
func (m *Manager) clearBuffer(ctx context.Context, args []string) (int, error) {
	buffer, open, err := m.shutGate(ctx, args)
	if err != nil {
		return 0, err
	}
	defer open()

	// Each reference is visited twice: here, and when it is cleared. So each visit counts half.
	references, err := m.history.CountBufferReferences(ctx, buffer.ID())
	if err != nil {
		return 0, err
	}
	var done int64
	progress := func(more int) {
		// One that is counted, and overwritten and cleared by the sweep before its turn, is
		// not missed.
		before := done / site.ExpiryBatch
		if done += int64(more); done/site.ExpiryBatch != before {
			control.ReporterOf(ctx).Progress(min(done/2, references), references)
		}
	}
	if references > 0 {
		control.ReporterOf(ctx).Progress(0, references)
	}
	count, err := m.visitRetained(ctx, buffer, nil, func() { progress(1) })
	if err != nil {
		return 0, err
	}
	partly := fmt.Sprintf("gonn could not finish draining buffer %s; some or all of its articles are gone for readers, so drain it again", args[0])
	if err := m.history.MarkBufferUnavailable(ctx, buffer.ID()); err != nil {
		return 0, &Fault{partly, err}
	}
	if err := clearBufferReferences(ctx, m.history, buffer.ID(), progress); err != nil {
		return 0, &Fault{partly, fmt.Errorf("clear drained references in buffer %s: %w", args[0], err)}
	}
	return count, nil
}

// clearBufferReferences deletes every reference to a drained buffer the way
// expiry clears unavailable ones: in bounded transactions, keeping history
// for the posting cutoff to prune. The caller has shut the buffer's gate, so no
// new reference appears behind the cursor. It calls cleared after each batch.
func clearBufferReferences(ctx context.Context, history ArticleStore, bufferID [16]byte, cleared func(int)) error {
	last, err := history.LastBufferReference(ctx, bufferID)
	if err != nil {
		return err
	}
	var previous int64
	for previous < last {
		refs, err := history.BufferReferencesAfter(ctx, bufferID, previous, last, site.ExpiryBatch)
		if err != nil || len(refs) == 0 {
			return err
		}
		previous = refs[len(refs)-1].HistoryID
		if _, err := history.ClearBodyReferences(ctx, refs); err != nil {
			return err
		}
		cleared(len(refs))
	}
	return nil
}

// RemoveBuffer removes a retired cycbuff that is ready for removal.
func (m *Manager) RemoveBuffer(ctx context.Context, args []string) (string, error) {
	for {
		buffer, removed, readiness, err := m.removeNamed(ctx, args, false)
		if err != nil {
			return "", err
		}
		name := args[0]
		if removed {
			return fmt.Sprintf("removed buffer %s\n", name), nil
		}
		if !readiness.retired {
			return "", fmt.Errorf("retire buffer %q before removing it", name)
		}
		why, err := m.whyKept(ctx, buffer, readiness)
		if err != nil {
			return "", err
		}
		if why != readyForRemoval {
			return "", fmt.Errorf("buffer %q is not ready for removal: %s", name, why)
		}
		// Its last reference went before they were counted.
	}
}

// AutoRemoveBuffer removes a retired cycbuff that is ready for removal, or
// marks one that is not ready yet, so that gonn removes it once it is. The
// mark takes effect at once, in the active configuration and in a pending
// proposal alike.
func (m *Manager) AutoRemoveBuffer(ctx context.Context, args []string) (string, error) {
	buffer, removed, readiness, err := m.removeNamed(ctx, args, true)
	if err != nil {
		return "", err
	}
	name := args[0]
	if removed {
		return fmt.Sprintf("removed buffer %s\n", name), nil
	}
	why, err := m.whyKept(ctx, buffer, readiness)
	if err != nil { // The mark is there all the same.
		why = articlesRemain
	}
	return fmt.Sprintf("buffer %s will be removed when empty (%s)\n", name, why), nil
}

// removeNamed removes the cycbuff named by the only argument if it is ready for
// removal, or returns why it is not. With mark, it marks a retired one that is not
// ready, and refuses one that is not retired.
func (m *Manager) removeNamed(ctx context.Context, args []string, mark bool) (*Buffer, bool, removalReadiness, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	buffer, err := m.findBuffer(args)
	if err == nil && m.syncing {
		err = errSyncing
	}
	if err != nil {
		return nil, false, removalReadiness{}, err
	}
	name := args[0]
	removed, readiness, err := m.removeIfReady(ctx, name)
	if err != nil || removed || !mark {
		return buffer, removed, readiness, err
	}
	if !readiness.retired {
		return nil, false, readiness, fmt.Errorf("retire buffer %q before removing it", name)
	}
	if err := m.markAutoRemove(name); err != nil {
		if _, hasWords := errors.AsType[*Fault](err); !hasWords {
			err = &Fault{fmt.Sprintf("gonn could not save that buffer %s is to be deleted once it is empty; nothing was changed", name), err}
		}
		return nil, false, readiness, err
	}
	return buffer, false, readiness, nil
}

// CleanupBuffers removes every retired cycbuff that is ready for removal and
// reports the retired ones it keeps, with the reason.
func (m *Manager) CleanupBuffers(ctx context.Context, args []string) (string, error) {
	if len(args) != 0 {
		return "", errors.New("cleanup takes no arguments")
	}
	retired, err := m.removeReady(ctx)
	var out strings.Builder
	for _, buffer := range retired {
		if buffer.removed {
			fmt.Fprintf(&out, "removed buffer %s\n", buffer.name)
			continue
		}
		why, countErr := m.whyKept(ctx, buffer.buffer, buffer.readiness)
		if countErr != nil {
			return out.String(), errors.Join(err, countErr)
		}
		fmt.Fprintf(&out, "kept buffer %s: %s\n", buffer.name, why)
	}
	if err == nil && out.Len() == 0 {
		return "no retired buffers\n", nil
	}
	return out.String(), err
}

// retiredBuffer is what removeReady did with a retired cycbuff.
type retiredBuffer struct {
	name      string
	buffer    *Buffer
	removed   bool
	readiness removalReadiness
}

// removeReady removes every cycbuff that is ready for removal. It returns all retired
// ones up to one that fails, in the order of the configuration.
func (m *Manager) removeReady(ctx context.Context) ([]retiredBuffer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.syncing {
		return nil, errSyncing
	}
	var all []retiredBuffer
	active := m.Active()
	for _, settings := range active.Config.Buffers {
		if !settings.Retired {
			continue
		}
		removed, readiness, err := m.removeIfReady(ctx, settings.Name)
		if err != nil {
			return all, err
		}
		all = append(all, retiredBuffer{settings.Name, active.Buffers[settings.Name], removed, readiness})
	}
	return all, nil
}

// RemoveMarkedBuffers removes each cycbuff marked for automatic removal
// that has become ready, logs each removal, and returns the names removed.
// The wrap sweep, daily expiry, and drain call it after they clear
// references. It takes the Manager's lock; the caller holds no buffer's
// gate. While a storage sync runs it does nothing; the next check catches
// up. While storage.yaml has changes that are not loaded, the buffers wait,
// with one line in the log.
func (m *Manager) RemoveMarkedBuffers(ctx context.Context) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.syncing {
		return nil
	}
	var removed []string
	for _, settings := range m.Active().Config.Buffers {
		if !settings.AutoRemove {
			continue
		}
		done, _, err := m.removeIfReady(ctx, settings.Name)
		if errors.Is(err, sitefile.ErrNotLoaded) {
			if m.unloadedWarned {
				continue
			}
			m.unloadedWarned = true
		}
		if err != nil {
			slog.Warn("remove buffer marked for automatic removal", "buffer", settings.Name, "error", err)
			continue
		}
		if done {
			slog.Info("removed buffer marked for automatic removal", "buffer", settings.Name)
			removed = append(removed, settings.Name)
			if m.removed != nil {
				m.removed(settings.Name)
			}
		}
	}
	return removed
}

// removeIfReady removes the named cycbuff if it is ready for removal, or
// returns why it is not. The caller holds the Manager's lock, so this does not
// wait for the gate. No filing is inside: the gate of a retired buffer lets
// none in.
func (m *Manager) removeIfReady(ctx context.Context, name string) (bool, removalReadiness, error) {
	buffer := m.Active().Buffers[name]
	if buffer == nil {
		return false, removalReadiness{}, fmt.Errorf("unknown buffer %q", name)
	}
	if !buffer.retired {
		return false, removalReadiness{}, nil
	}
	open, ok := buffer.filings.TryShut()
	if !ok {
		return false, removalReadiness{retired: true, busy: true}, nil
	}
	defer open()
	readiness, err := m.removalReadiness(ctx, true, buffer)
	if err != nil || !readiness.ready() {
		return false, readiness, err
	}
	return true, readiness, m.deleteBuffer(name, buffer)
}

// removalReadiness says whether a cycbuff is ready for removal: retired,
// with no article references left.
type removalReadiness struct {
	retired    bool
	busy       bool // Another command, such as drain, has shut its gate.
	referenced bool
}

func (r removalReadiness) ready() bool {
	return r.retired && !r.busy && !r.referenced
}

const (
	readyForRemoval = "ready for removal"
	articlesRemain  = "article references remain"
)

// whyKept says why a retired cycbuff was not ready for removal, or readyForRemoval if
// its last reference is gone by now. It counts the references, which takes long with
// many. So the caller does not hold the Manager's lock.
func (m *Manager) whyKept(ctx context.Context, buffer *Buffer, readiness removalReadiness) (string, error) {
	if readiness.busy {
		return "another command is working on it", nil
	}
	count, err := m.history.CountBufferReferences(ctx, buffer.ID())
	switch {
	case err != nil:
		return "", err
	case count == 0:
		return readyForRemoval, nil
	case count == 1:
		return "1 article reference remains", nil
	}
	return fmt.Sprintf("%d %s", count, articlesRemain), nil
}

// removalReadiness looks for one reference to a retired cycbuff, and does not
// count them; an active cycbuff is never ready, so it needs none. To act on the
// result, the caller has shut the buffer's gate, so no filing adds a
// reference meanwhile.
func (m *Manager) removalReadiness(ctx context.Context, retired bool, buffer *Buffer) (removalReadiness, error) {
	if !retired {
		return removalReadiness{}, nil
	}
	last, err := m.history.LastBufferReference(ctx, buffer.ID())
	return removalReadiness{retired: true, referenced: last != 0}, err
}
