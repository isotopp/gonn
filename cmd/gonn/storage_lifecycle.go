package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"gonn/internal/metadata"
	"gonn/internal/sitefile"
	"gonn/internal/storage"
)

func longStorageAction(action string) bool {
	switch action {
	case "storage.sync", "storage.buffer.list", "storage.buffer.drain", "storage.buffer.remove",
		"storage.buffer.autoremove", "storage.buffer.cleanup", "operator.expire":
		return true
	default:
		return false
	}
}

// The buffer lifecycle commands below change storage step by step, so they
// hold the storage lock from start to end, as they held the daemon's mutex
// before storage was a package. They run under the daemon's mutex too, as
// every control action that changes storage does; it comes first in the
// lock order.

func (s *controlServer) listBuffers(ctx context.Context, args []string) (string, error) {
	if len(args) > 1 {
		return "", errors.New("expected at most one cycbuff name")
	}
	s.storage.Lock()
	defer s.storage.Unlock()
	var out strings.Builder
	if len(args) == 1 {
		buffer, err := s.storage.FindBuffer(args)
		if err != nil {
			return "", err
		}
		fmt.Fprintln(&out, "Message-ID\tPosted\tPosting cutoff")
		_, err = s.visitRetained(ctx, buffer, func(ref metadata.BufferReference) {
			deadline := ref.PostedAt.Add(s.cfg.Articles.HistoryWindow)
			fmt.Fprintf(&out, "%s\t%s\t%s\n", ref.MessageID, ref.PostedAt.Format(time.RFC3339), deadline.Format(time.RFC3339))
		})
		return out.String(), err
	}
	// Group the cycbuffs by metabuf: metabufs and their members in
	// configuration order. A metabuf without members still gets a row.
	active := s.storage.ActiveLocked()
	cfg := active.Config
	fmt.Fprintln(&out, "Metabuf\tMember\tCapacity\tWrite state\tRetained articles")
	for _, metabuf := range cfg.Metabufs {
		if len(metabuf.Members) == 0 {
			fmt.Fprintf(&out, "%s\t-\t-\t-\t-\n", metabuf.Name)
		}
		for _, name := range metabuf.Members {
			buffer := active.Buffers[name]
			count, err := s.visitRetained(ctx, buffer, nil)
			if err != nil {
				return "", err
			}
			state, err := s.listedWriteState(ctx, cfg.Buffers[storage.BufferIndex(cfg.Buffers, name)], buffer)
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&out, "%s\t%s\t%s\t%s\t%d\n", metabuf.Name, name, sitefile.FormatCapacity(buffer.Size()), state, count)
		}
	}
	return out.String(), nil
}

// listedWriteState is a member's write state in buffer list: active, or
// retired with its automatic-removal mark and whether no article references
// it any longer, so it is ready for removal.
func (s *controlServer) listedWriteState(ctx context.Context, settings storage.BufferSettings, buffer *storage.Buffer) (string, error) {
	if !settings.Retired {
		return "active", nil
	}
	state := "retired"
	if settings.AutoRemove {
		state += ", auto-remove"
	}
	readiness, err := s.removalReadiness(ctx, true, buffer)
	if err != nil {
		return "", err
	}
	if readiness.ready() {
		state += ", ready for removal"
	}
	return state, nil
}

func (s *controlServer) visitRetained(ctx context.Context, buffer *storage.Buffer, visit func(metadata.BufferReference)) (int, error) {
	count := 0
	err := s.admission.history.VisitBufferReferences(ctx, buffer.ID(), func(ref metadata.BufferReference) error {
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

// retireBuffer takes a cycbuff out of its metabuf's rotation. When it was
// the current member, the next active member becomes current before the
// command returns.
func (s *controlServer) retireBuffer(ctx context.Context, args []string) (string, error) {
	m := s.storage
	m.Lock()
	defer m.Unlock()
	buffer, err := m.FindBuffer(args)
	if err != nil {
		return "", err
	}
	if m.Syncing() {
		return "", errors.New("storage sync is in progress")
	}
	name := args[0]
	if err := m.Retire(ctx, name, buffer); err != nil {
		return "", err
	}
	return fmt.Sprintf("retired cycbuff %s\n", name), nil
}

// drainBuffer expires every article in a cycbuff, then removes the cycbuffs
// marked for automatic removal that have become ready.
func (s *controlServer) drainBuffer(ctx context.Context, args []string) (string, error) {
	s.storage.Lock()
	defer s.storage.Unlock()
	buffer, err := s.storage.FindBuffer(args)
	if err != nil {
		return "", err
	}
	count, err := s.clearBuffer(ctx, args[0], buffer)
	if err != nil {
		return "", err
	}
	out := fmt.Sprintf("expired %d article(s) in cycbuff %s\n", count, args[0])
	for _, name := range s.removeMarkedBuffers(ctx) {
		out += fmt.Sprintf("removed cycbuff %s\n", name)
	}
	return out, nil
}

func (s *controlServer) clearBuffer(ctx context.Context, name string, buffer *storage.Buffer) (int, error) {
	buffer.Lock()
	defer buffer.Unlock()

	count, err := s.visitRetained(ctx, buffer, nil)
	if err != nil {
		return 0, err
	}
	if err := s.admission.history.MarkBufferUnavailable(ctx, buffer.ID()); err != nil {
		return 0, err
	}
	if err := clearBufferReferences(ctx, s.admission.history, buffer.ID()); err != nil {
		return 0, fmt.Errorf("clear drained references in cycbuff %s: %w", name, err)
	}
	return count, nil
}

// clearBufferReferences deletes every reference to a drained buffer the way
// expiry clears unavailable ones: in bounded transactions, keeping history
// for the posting cutoff to prune. The caller holds the writers lock, so no
// new reference appears behind the cursor.
func clearBufferReferences(ctx context.Context, history *metadata.Store, bufferID [16]byte) error {
	last, err := history.LastBufferReference(ctx, bufferID)
	if err != nil {
		return err
	}
	var previous int64
	for previous < last {
		refs, err := history.BufferReferencesAfter(ctx, bufferID, previous, last, expiryBatch)
		if err != nil || len(refs) == 0 {
			return err
		}
		previous = refs[len(refs)-1].HistoryID
		if _, err := history.ClearBodyReferences(ctx, refs); err != nil {
			return err
		}
	}
	return nil
}

func (s *controlServer) removeBuffer(ctx context.Context, args []string) (string, error) {
	m := s.storage
	m.Lock()
	defer m.Unlock()
	buffer, err := m.FindBuffer(args)
	if err != nil {
		return "", err
	}
	if m.Syncing() {
		return "", errors.New("storage sync is in progress")
	}

	buffer.Lock()
	defer buffer.Unlock()
	name := args[0]
	readiness, err := s.removalReadiness(ctx, buffer.Retired(), buffer)
	if err != nil {
		return "", err
	}
	if err := readiness.refusal(name); err != nil {
		return "", err
	}
	if err := s.storage.DeleteBuffer(name, buffer); err != nil {
		return "", err
	}
	return fmt.Sprintf("removed cycbuff %s\n", name), nil
}

// autoRemoveBuffer removes a retired cycbuff that is ready for removal, or
// marks one that is not ready yet, so that gonn removes it once it is. The
// mark takes effect at once, in the active configuration and in a pending
// proposal alike.
func (s *controlServer) autoRemoveBuffer(ctx context.Context, args []string) (string, error) {
	m := s.storage
	m.Lock()
	defer m.Unlock()
	buffer, err := m.FindBuffer(args)
	if err != nil {
		return "", err
	}
	if m.Syncing() {
		return "", errors.New("storage sync is in progress")
	}

	buffer.Lock()
	defer buffer.Unlock()
	name := args[0]
	readiness, err := s.removalReadiness(ctx, buffer.Retired(), buffer)
	if err != nil {
		return "", err
	}
	switch {
	case !readiness.retired:
		return "", readiness.refusal(name)
	case readiness.ready():
		if err := s.storage.DeleteBuffer(name, buffer); err != nil {
			return "", err
		}
		return fmt.Sprintf("removed cycbuff %s\n", name), nil
	}
	if err := m.MarkAutoRemove(name); err != nil {
		return "", err
	}
	return fmt.Sprintf("cycbuff %s will be removed when empty (%s)\n", name, readiness), nil
}

// cleanupBuffers removes every retired cycbuff that is ready for removal and
// reports the retired ones it keeps, with the reason.
func (s *controlServer) cleanupBuffers(ctx context.Context, args []string) (string, error) {
	if len(args) != 0 {
		return "", errors.New("cleanup takes no arguments")
	}
	m := s.storage
	m.Lock()
	defer m.Unlock()
	if m.Syncing() {
		return "", errors.New("storage sync is in progress")
	}
	var out strings.Builder
	for _, settings := range slices.Clone(m.ActiveLocked().Config.Buffers) {
		if !settings.Retired {
			continue
		}
		removed, readiness, err := s.removeIfReady(ctx, settings.Name)
		if err != nil {
			return out.String(), err
		}
		if removed {
			fmt.Fprintf(&out, "removed cycbuff %s\n", settings.Name)
		} else {
			fmt.Fprintf(&out, "kept cycbuff %s: %s\n", settings.Name, readiness)
		}
	}
	if out.Len() == 0 {
		return "no retired cycbuffs\n", nil
	}
	return out.String(), nil
}

// removeMarkedBuffers removes each cycbuff marked for automatic removal that
// has become ready, and logs each removal. The wrap sweep, expiry, and drain
// call it after they clear references. The caller holds s.mu, as for every
// control action that changes storage, then the storage lock, and no
// buffer's writers lock. While a storage sync runs it does nothing; the
// next check catches up.
func (s *controlServer) removeMarkedBuffers(ctx context.Context) []string {
	m := s.storage
	if m.Syncing() {
		return nil
	}
	var removed []string
	for _, settings := range slices.Clone(m.ActiveLocked().Config.Buffers) {
		if !settings.AutoRemove {
			continue
		}
		done, _, err := s.removeIfReady(ctx, settings.Name)
		if err != nil {
			slog.Warn("remove cycbuff marked for automatic removal", "cycbuff", settings.Name, "error", err)
			continue
		}
		if done {
			slog.Info("removed cycbuff marked for automatic removal", "cycbuff", settings.Name)
			removed = append(removed, settings.Name)
		}
	}
	return removed
}

// removeIfReady removes the named cycbuff if it is ready for removal, or
// returns why it is not. The caller holds s.mu and the storage lock.
func (s *controlServer) removeIfReady(ctx context.Context, name string) (bool, removalReadiness, error) {
	buffer := s.storage.ActiveLocked().Buffers[name]
	if buffer == nil {
		return false, removalReadiness{}, fmt.Errorf("unknown cycbuff %q", name)
	}
	buffer.Lock()
	defer buffer.Unlock()
	readiness, err := s.removalReadiness(ctx, buffer.Retired(), buffer)
	if err != nil || !readiness.ready() {
		return false, readiness, err
	}
	return true, readiness, s.storage.DeleteBuffer(name, buffer)
}

// removalReadiness says whether a cycbuff is ready for removal: retired,
// with no article references left.
type removalReadiness struct {
	retired    bool
	references int64
}

func (r removalReadiness) ready() bool {
	return r.retired && r.references == 0
}

// String says why the cycbuff is not ready for removal, or that it is.
func (r removalReadiness) String() string {
	switch {
	case !r.retired:
		return "not retired"
	case r.references == 0:
		return "ready for removal"
	case r.references == 1:
		return "1 article reference remains"
	}
	return fmt.Sprintf("%d article references remain", r.references)
}

// refusal is the error that refuses to remove the cycbuff name, or nil when
// it is ready for removal.
func (r removalReadiness) refusal(name string) error {
	switch {
	case !r.retired:
		return fmt.Errorf("retire cycbuff %q before removing it", name)
	case r.ready():
		return nil
	}
	return fmt.Errorf("cycbuff %q is not ready for removal: %s", name, r)
}

// removalReadiness counts the references to a retired cycbuff in one
// query; an active cycbuff is never ready, so it needs none. To act on the
// result, the caller holds the buffer's writers lock, so no filing adds a
// reference meanwhile.
func (s *controlServer) removalReadiness(ctx context.Context, retired bool, buffer *storage.Buffer) (removalReadiness, error) {
	if !retired {
		return removalReadiness{}, nil
	}
	count, err := s.admission.history.CountBufferReferences(ctx, buffer.ID())
	return removalReadiness{retired: true, references: count}, err
}
