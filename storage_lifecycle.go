package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gonn/internal/metadata"
)

func longStorageAction(action string) bool {
	switch action {
	case "storage.sync", "storage.buffer.list", "storage.buffer.drain", "storage.buffer.remove", "operator.expire":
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
			state := "active"
			if cfg.Buffers[bufferIndex(cfg.Buffers, name)].Retired {
				state = "retired"
			}
			fmt.Fprintf(&out, "%s\t%s\t%s\t%s\t%d\n", metabuf.Name, name, formatBufferCapacity(buffer.Size()), state, count)
		}
	}
	return out.String(), nil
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

func (s *controlServer) retireBuffer(args []string) (string, error) {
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

	buffer.writers.Lock()
	defer buffer.writers.Unlock()
	if buffer.retired {
		return "", fmt.Errorf("cycbuff %q is already retired", name)
	}
	cfg := markBufferRetired(m.active.config, name)
	if err := m.publishBufferChange(cfg, markBufferRetired, name); err != nil {
		return "", err
	}
	buffer.retired = true
	m.active.config = cfg
	return fmt.Sprintf("retired cycbuff %s\n", name), nil
}

func (s *controlServer) drainBuffer(ctx context.Context, args []string) (string, error) {
	buffer, err := s.storage.findBuffer(args)
	if err != nil {
		return "", err
	}
	buffer.writers.Lock()
	defer buffer.writers.Unlock()

	count, err := s.visitRetained(ctx, buffer, nil)
	if err != nil {
		return "", err
	}
	if err := s.admission.history.MarkBufferUnavailable(ctx, buffer.ID()); err != nil {
		return "", err
	}
	if err := clearBufferReferences(ctx, s.admission.history, buffer.ID()); err != nil {
		return "", fmt.Errorf("clear drained references in cycbuff %s: %w", args[0], err)
	}
	return fmt.Sprintf("expired %d article(s) in cycbuff %s\n", count, args[0]), nil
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
	if !buffer.retired {
		return "", fmt.Errorf("retire cycbuff %q before removing it", name)
	}
	referenced, err := s.admission.history.HasBufferReferences(ctx, buffer.ID())
	if err != nil {
		return "", err
	}
	if referenced {
		return "", fmt.Errorf("cycbuff %q still has article references", name)
	}

	path := m.bufferPath(name)
	marker := bufferRemovalPath(path)
	if info, err := existingRegularFile(marker); err != nil || info != nil {
		if err == nil {
			err = fmt.Errorf("cycbuff removal path %s already exists", marker)
		}
		return "", err
	}
	removePublishedBufferLink(path)
	if err := os.Rename(path, marker); err != nil {
		return "", err
	}
	if err := syncStorageDirectory(m.dir); err != nil {
		return "", errors.Join(err, os.Rename(marker, path))
	}

	cfg := removeNamedBuffer(m.active.config, name)
	if err := m.publishBufferChange(cfg, removeNamedBuffer, name); err != nil {
		return "", errors.Join(err, os.Rename(marker, path))
	}
	next := maps.Clone(m.active.buffers)
	delete(next, name)
	m.active.buffers, m.active.config = next, cfg
	// Keep the data file recoverable until the manifest change is durable.
	if err := syncStorageDirectory(m.site); err != nil {
		return "", errors.Join(fmt.Errorf("confirm cycbuff removal in the active manifest: %w", err), buffer.Close())
	}
	if err := errors.Join(buffer.Close(), os.Remove(marker)); err != nil {
		return "", fmt.Errorf("removed cycbuff %q from configuration but could not finish deleting its file: %w", name, err)
	}
	return fmt.Sprintf("removed cycbuff %s\n", name), nil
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
	next := cloneStorageConfiguration(cfg)
	if index := bufferIndex(next.Buffers, name); index >= 0 {
		next.Buffers[index].Retired = true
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
	draftPath := sitePath(m.site, storageDraftFilename)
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
	if err := replaceYAML(sitePath(m.site, storageRulesFilename), cfg); err != nil {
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
