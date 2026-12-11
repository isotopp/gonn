package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gonn/internal/metadata"
	"gonn/internal/sitefile"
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

func (s *controlServer) listBuffers(ctx context.Context, args []string) (string, error) {
	if len(args) > 1 {
		return "", errors.New("expected at most one cycbuff name")
	}
	var out strings.Builder
	if len(args) == 1 {
		buffer, err := s.storage.findBuffer(args)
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
	cfg := s.storage.active.config
	fmt.Fprintln(&out, "Metabuf\tMember\tCapacity\tWrite state\tRetained articles")
	for _, metabuf := range cfg.Metabufs {
		if len(metabuf.Members) == 0 {
			fmt.Fprintf(&out, "%s\t-\t-\t-\t-\n", metabuf.Name)
		}
		for _, name := range metabuf.Members {
			buffer := s.storage.active.buffers[name]
			count, err := s.visitRetained(ctx, buffer, nil)
			if err != nil {
				return "", err
			}
			state, err := s.listedWriteState(ctx, cfg.Buffers[bufferIndex(cfg.Buffers, name)], buffer)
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
func (s *controlServer) listedWriteState(ctx context.Context, settings storageBufferSettings, buffer *storageBuffer) (string, error) {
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

func (s *controlServer) visitRetained(ctx context.Context, buffer *storageBuffer, visit func(metadata.BufferReference)) (int, error) {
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
	buffer, err := m.findBuffer(args)
	if err != nil {
		return "", err
	}
	if m.syncing {
		return "", errors.New("storage sync is in progress")
	}
	name := args[0]
	if err := m.active.config.checkRetirement(name); err != nil {
		return "", err
	}
	if err := m.markRetired(name, buffer); err != nil {
		return "", err
	}
	// The gate is released: filings take the turn lock before the gate.
	if metabuf := m.active.metabufOf(name); metabuf != "" {
		if err := s.admission.rotation.leave(ctx, m.active, metabuf, name); err != nil {
			return "", fmt.Errorf("retired cycbuff %s, but could not switch metabuf %s to its next member: %w", name, metabuf, err)
		}
	}
	return fmt.Sprintf("retired cycbuff %s\n", name), nil
}

// markRetired publishes the retirement under the buffer's gate, so no filing
// appends to the cycbuff once it returns.
func (m *storageManager) markRetired(name string, buffer *storageBuffer) error {
	buffer.writers.Lock()
	defer buffer.writers.Unlock()
	if buffer.retired {
		return fmt.Errorf("cycbuff %q is already retired", name)
	}
	cfg := markBufferRetired(m.active.config, name)
	if err := m.publishBufferChange(cfg, markBufferRetired, name); err != nil {
		return err
	}
	buffer.retired = true
	m.active.config = cfg
	return nil
}

// drainBuffer expires every article in a cycbuff, then removes the cycbuffs
// marked for automatic removal that have become ready.
func (s *controlServer) drainBuffer(ctx context.Context, args []string) (string, error) {
	buffer, err := s.storage.findBuffer(args)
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

func (s *controlServer) clearBuffer(ctx context.Context, name string, buffer *storageBuffer) (int, error) {
	buffer.writers.Lock()
	defer buffer.writers.Unlock()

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
	buffer, err := m.findBuffer(args)
	if err != nil {
		return "", err
	}
	if m.syncing {
		return "", errors.New("storage sync is in progress")
	}

	buffer.writers.Lock()
	defer buffer.writers.Unlock()
	name := args[0]
	readiness, err := s.removalReadiness(ctx, buffer.retired, buffer)
	if err != nil {
		return "", err
	}
	if err := readiness.refusal(name); err != nil {
		return "", err
	}
	if err := s.deleteBuffer(name, buffer); err != nil {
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
	buffer, err := m.findBuffer(args)
	if err != nil {
		return "", err
	}
	if m.syncing {
		return "", errors.New("storage sync is in progress")
	}

	buffer.writers.Lock()
	defer buffer.writers.Unlock()
	name := args[0]
	readiness, err := s.removalReadiness(ctx, buffer.retired, buffer)
	if err != nil {
		return "", err
	}
	switch {
	case !readiness.retired:
		return "", readiness.refusal(name)
	case readiness.ready():
		if err := s.deleteBuffer(name, buffer); err != nil {
			return "", err
		}
		return fmt.Sprintf("removed cycbuff %s\n", name), nil
	}
	cfg := markBufferAutoRemove(m.active.config, name)
	if err := m.publishBufferChange(cfg, markBufferAutoRemove, name); err != nil {
		return "", err
	}
	m.active.config = cfg
	return fmt.Sprintf("cycbuff %s will be removed when empty (%s)\n", name, readiness), nil
}

// cleanupBuffers removes every retired cycbuff that is ready for removal and
// reports the retired ones it keeps, with the reason.
func (s *controlServer) cleanupBuffers(ctx context.Context, args []string) (string, error) {
	if len(args) != 0 {
		return "", errors.New("cleanup takes no arguments")
	}
	m := s.storage
	if m.syncing {
		return "", errors.New("storage sync is in progress")
	}
	var out strings.Builder
	for _, settings := range slices.Clone(m.active.config.Buffers) {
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
// control action that changes storage, and no buffer's writers lock. While
// a storage sync runs it does nothing; the next check catches up.
func (s *controlServer) removeMarkedBuffers(ctx context.Context) []string {
	m := s.storage
	if m.syncing {
		return nil
	}
	var removed []string
	for _, settings := range slices.Clone(m.active.config.Buffers) {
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
// returns why it is not. The caller holds s.mu.
func (s *controlServer) removeIfReady(ctx context.Context, name string) (bool, removalReadiness, error) {
	buffer := s.storage.active.buffers[name]
	if buffer == nil {
		return false, removalReadiness{}, fmt.Errorf("unknown cycbuff %q", name)
	}
	buffer.writers.Lock()
	defer buffer.writers.Unlock()
	readiness, err := s.removalReadiness(ctx, buffer.retired, buffer)
	if err != nil || !readiness.ready() {
		return false, readiness, err
	}
	return true, readiness, s.deleteBuffer(name, buffer)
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
func (s *controlServer) removalReadiness(ctx context.Context, retired bool, buffer *storageBuffer) (removalReadiness, error) {
	if !retired {
		return removalReadiness{}, nil
	}
	count, err := s.admission.history.CountBufferReferences(ctx, buffer.ID())
	return removalReadiness{retired: true, references: count}, err
}

// deleteBuffer removes a cycbuff that is ready for removal through the
// crash-safe path: rename the data file to its removal marker, publish the
// configuration without the cycbuff, then delete the marker. Startup
// recovery finishes or undoes a removal that stopped in between. The caller
// holds s.mu and the buffer's writers lock.
func (s *controlServer) deleteBuffer(name string, buffer *storageBuffer) error {
	m := s.storage
	path := m.bufferPath(name)
	marker := bufferRemovalPath(path)
	if info, err := existingRegularFile(marker); err != nil || info != nil {
		if err == nil {
			err = fmt.Errorf("cycbuff removal path %s already exists", marker)
		}
		return err
	}
	removePublishedBufferLink(path)
	if err := os.Rename(path, marker); err != nil {
		return err
	}
	if err := syncStorageDirectory(m.dir); err != nil {
		return errors.Join(err, os.Rename(marker, path))
	}

	cfg := removeNamedBuffer(m.active.config, name)
	if err := m.publishBufferChange(cfg, removeNamedBuffer, name); err != nil {
		return errors.Join(err, os.Rename(marker, path))
	}
	next := maps.Clone(m.active.buffers)
	delete(next, name)
	m.active.buffers, m.active.config = next, cfg
	// Keep the data file recoverable until the manifest change is durable.
	if err := syncStorageDirectory(m.site); err != nil {
		return errors.Join(fmt.Errorf("confirm cycbuff removal in the active manifest: %w", err), buffer.Close())
	}
	if err := errors.Join(buffer.Close(), os.Remove(marker)); err != nil {
		return fmt.Errorf("removed cycbuff %q from configuration but could not finish deleting its file: %w", name, err)
	}
	return nil
}

func (m *storageManager) findBuffer(args []string) (*storageBuffer, error) {
	if len(args) != 1 {
		return nil, errors.New("expected a cycbuff name")
	}
	buffer := m.active.buffers[args[0]]
	if buffer == nil {
		return nil, fmt.Errorf("unknown cycbuff %q", args[0])
	}
	return buffer, nil
}

// checkRetirement refuses to retire the last active member of a metabuf
// that an active rule names, because the rule would lose its destination.
func (cfg storageConfiguration) checkRetirement(name string) error {
	for _, metabuf := range cfg.Metabufs {
		if !slices.Contains(metabuf.Members, name) {
			continue
		}
		for _, member := range metabuf.Members {
			index := bufferIndex(cfg.Buffers, member)
			if member != name && index >= 0 && !cfg.Buffers[index].Retired {
				return nil
			}
		}
		for _, rule := range cfg.Rules {
			if rule.Destination == metabuf.Name {
				return fmt.Errorf("redirect active storage rule %q before retiring cycbuff %q, the last active member of metabuf %q", rule.Name, name, metabuf.Name)
			}
		}
	}
	return nil
}

func bufferIndex(settings []storageBufferSettings, name string) int {
	return slices.IndexFunc(settings, func(buffer storageBufferSettings) bool { return buffer.Name == name })
}

func markBufferRetired(cfg storageConfiguration, name string) storageConfiguration {
	return changeBufferSettings(cfg, name, func(settings *storageBufferSettings) { settings.Retired = true })
}

func markBufferAutoRemove(cfg storageConfiguration, name string) storageConfiguration {
	return changeBufferSettings(cfg, name, func(settings *storageBufferSettings) { settings.AutoRemove = true })
}

// changeBufferSettings returns a copy of cfg in which change has been
// applied to the named cycbuff's settings, if cfg has that cycbuff.
func changeBufferSettings(cfg storageConfiguration, name string, change func(*storageBufferSettings)) storageConfiguration {
	next := cloneStorageConfiguration(cfg)
	if index := bufferIndex(next.Buffers, name); index >= 0 {
		change(&next.Buffers[index])
	}
	return next
}

// removeNamedBuffer drops a cycbuff and its metabuf membership. The metabuf
// stays, possibly without members.
func removeNamedBuffer(cfg storageConfiguration, name string) storageConfiguration {
	next := cloneStorageConfiguration(cfg)
	if index := bufferIndex(next.Buffers, name); index >= 0 {
		next.Buffers = slices.Delete(next.Buffers, index, index+1)
	}
	for i, metabuf := range next.Metabufs {
		next.Metabufs[i].Members = slices.DeleteFunc(metabuf.Members, func(member string) bool { return member == name })
	}
	return next
}

func (m *storageManager) publishBufferChange(cfg storageConfiguration, change func(storageConfiguration, string) storageConfiguration, name string) error {
	draftPath := sitefile.Path(m.site, storageDraftFilename)
	draft, err := readStorageConfiguration(draftPath)
	haveDraft := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if haveDraft {
		if err := m.saveDraft(change(withImplicitMetabufs(draft), name)); err != nil {
			return err
		}
	}
	if err := sitefile.ReplaceYAML(sitefile.Path(m.site, storageRulesFilename), cfg); err != nil {
		if haveDraft {
			return errors.Join(err, m.saveDraft(draft))
		}
		return err
	}
	return nil
}

const removalSuffix = ".cycbuff.removing"

func bufferRemovalPath(path string) string {
	return filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".removing")
}

// recoverBufferRemovals uses the active manifest as the commit record for a
// removal that stopped between renaming the data file and deleting it.
func (m *storageManager) recoverBufferRemovals(active map[string]bufferDefinition) error {
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		prefix, found := strings.CutSuffix(entry.Name(), removalSuffix)
		if !found || !strings.HasPrefix(prefix, ".") || !entry.Type().IsRegular() {
			continue
		}
		name := strings.TrimPrefix(prefix, ".")
		if !validStorageName(name) {
			continue
		}
		marker := filepath.Join(m.dir, entry.Name())
		if _, kept := active[name]; !kept {
			if err := os.Remove(marker); err != nil {
				return err
			}
			continue
		}
		path := m.bufferPath(name)
		if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
			if err != nil {
				return err
			}
			return fmt.Errorf("cycbuff %q has both a published file and a removal marker", name)
		}
		if err := os.Rename(marker, path); err != nil {
			return err
		}
	}
	return nil
}
