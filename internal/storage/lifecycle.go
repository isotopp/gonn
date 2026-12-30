package storage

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

	"gonn/internal/sitefile"
)

// retire takes the cycbuff name, which is buffer, out of its metabuf's
// rotation. It refuses to retire the last active member of a metabuf that
// an active rule names. When the buffer was the current member, the next
// active member becomes current before retire returns. The caller holds
// the lock, has shut the buffer's gate and has checked that no sync is in
// progress.
func (m *Manager) retire(ctx context.Context, name string, buffer *Buffer) error {
	if err := m.Active().Config.checkRetirement(name); err != nil {
		return err
	}
	unsynced, err := m.markRetired(name, buffer)
	if err != nil {
		return err
	}
	active := m.Active()
	if metabuf := active.metabufOf(name); metabuf != "" {
		if err := m.rotation.leave(ctx, active, metabuf, name); err != nil {
			done := fmt.Sprintf("retired buffer %s, but could not switch metabuf %s to its next member", name, metabuf)
			return &Fault{done, fmt.Errorf("%s: %w", done, errors.Join(err, unsynced))}
		}
	}
	return notConfirmed(fmt.Sprintf("retired buffer %s", name), unsynced)
}

// markAutoRemove marks a retired cycbuff for automatic removal, in the
// active configuration and in a pending proposal alike. The caller holds
// the lock.
func (m *Manager) markAutoRemove(name string) error {
	active := m.Active()
	cfg := markBufferAutoRemove(active.Config, name)
	unsynced, err := m.publishBufferChange(cfg, markBufferAutoRemove, name)
	if err != nil {
		return err
	}
	active.Config = cfg
	m.activate(active)
	return notConfirmed(fmt.Sprintf("buffer %s will be removed when empty", name), unsynced)
}

// markRetired publishes the retirement. The caller has shut the buffer's gate,
// so no filing appends to the cycbuff any more. A filing that then finds it
// retired reads the new configuration. The errors are those of saveRules.
func (m *Manager) markRetired(name string, buffer *Buffer) (unsynced, err error) {
	if buffer.retired {
		return nil, fmt.Errorf("buffer %q is already retired", name)
	}
	active := m.Active()
	cfg := markBufferRetired(active.Config, name)
	unsynced, err = m.publishBufferChange(cfg, markBufferRetired, name)
	if err != nil {
		return nil, err
	}
	active.Config = cfg
	m.activate(active)
	buffer.retired = true
	return unsynced, nil
}

// deleteBuffer removes a cycbuff that is ready for removal through the
// crash-safe path: rename the data file to its removal marker, publish the
// configuration without the cycbuff, then delete the marker. Startup
// recovery finishes or undoes a removal that stopped in between. The caller
// holds the lock, has shut the buffer's gate, and has checked that no article
// references the buffer.
func (m *Manager) deleteBuffer(name string, buffer *Buffer) error {
	// publishBufferChange checks too, but only after the file was renamed.
	if err := m.checkRulesLoaded(); err != nil {
		return err
	}
	path := m.bufferPath(name)
	marker := bufferRemovalPath(path)
	if info, err := existingRegularFile(marker); err != nil || info != nil {
		if err == nil {
			err = &Fault{fmt.Sprintf("the storage directory has a file from an earlier removal of buffer %s, so nothing was deleted; the next start of gonn deals with it", name),
				fmt.Errorf("buffer removal path %s already exists", marker)}
		}
		return err
	}
	removePublishedBufferLink(path)
	if err := os.Rename(path, marker); err != nil {
		return err
	}
	if err := syncDirectory(m.dir); err != nil {
		return errors.Join(err, os.Rename(marker, path))
	}

	active := m.Active()
	cfg := removeNamedBuffer(active.Config, name)
	unsynced, err := m.publishBufferChange(cfg, removeNamedBuffer, name)
	if err != nil {
		return errors.Join(err, os.Rename(marker, path))
	}
	active.Buffers, active.Config = maps.Clone(active.Buffers), cfg
	delete(active.Buffers, name)
	m.activate(active)
	buffer.reading.Lock() // Until the file is closed.
	defer buffer.reading.Unlock()
	if unsynced != nil {
		// The old storage.yaml may come back, and then the next start needs the file.
		return notConfirmed(fmt.Sprintf("gonn does not use buffer %s any more, and its next start deletes the file", name), errors.Join(unsynced, buffer.Close()))
	}
	left := fmt.Sprintf("gonn does not use buffer %s any more, but could not delete its file; the next start of gonn does that", name)
	if err := errors.Join(buffer.Close(), os.Remove(marker)); err != nil {
		return &Fault{left, fmt.Errorf("removed buffer %q from configuration but could not finish deleting its file: %w", name, err)}
	}
	return nil
}

// findBuffer returns the active cycbuff named by the only argument.
func (m *Manager) findBuffer(args []string) (*Buffer, error) {
	if len(args) != 1 {
		return nil, errors.New("expected a buffer name")
	}
	buffer := m.Active().Buffers[args[0]]
	if buffer == nil {
		return nil, fmt.Errorf("unknown buffer %q", args[0])
	}
	return buffer, nil
}

// checkRetirement refuses to retire the last active member of a metabuf
// that an active rule names, because the rule would lose its destination.
func (cfg Configuration) checkRetirement(name string) error {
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
				return fmt.Errorf("redirect active storage rule %q before retiring buffer %q, the last active member of metabuf %q", rule.Name, name, metabuf.Name)
			}
		}
	}
	return nil
}

// bufferIndex returns the index of the cycbuff name in settings, or -1.
func bufferIndex(settings []BufferSettings, name string) int {
	return slices.IndexFunc(settings, func(buffer BufferSettings) bool { return buffer.Name == name })
}

func markBufferRetired(cfg Configuration, name string) Configuration {
	return changeBufferSettings(cfg, name, func(settings *BufferSettings) { settings.Retired = true })
}

func markBufferAutoRemove(cfg Configuration, name string) Configuration {
	return changeBufferSettings(cfg, name, func(settings *BufferSettings) { settings.AutoRemove = true })
}

// changeBufferSettings returns a copy of cfg in which change has been
// applied to the named cycbuff's settings, if cfg has that cycbuff.
func changeBufferSettings(cfg Configuration, name string, change func(*BufferSettings)) Configuration {
	next := cloneConfiguration(cfg)
	if index := bufferIndex(next.Buffers, name); index >= 0 {
		change(&next.Buffers[index])
	}
	return next
}

// removeNamedBuffer drops a cycbuff and its metabuf membership. The metabuf
// stays, possibly without members.
func removeNamedBuffer(cfg Configuration, name string) Configuration {
	next := cloneConfiguration(cfg)
	if index := bufferIndex(next.Buffers, name); index >= 0 {
		next.Buffers = slices.Delete(next.Buffers, index, index+1)
	}
	for i, metabuf := range next.Metabufs {
		next.Metabufs[i].Members = slices.DeleteFunc(metabuf.Members, func(member string) bool { return member == name })
	}
	return next
}

// publishBufferChange requires mu. It saves cfg, which is the active
// configuration with change made to the named cycbuff, and makes the same change
// in a pending proposal. It refuses if storage.yaml has changes that are not
// loaded. The errors are those of saveRules.
func (m *Manager) publishBufferChange(cfg Configuration, change func(Configuration, string) Configuration, name string) (unsynced, err error) {
	if err := m.checkRulesLoaded(); err != nil {
		return nil, err
	}
	draftPath := sitefile.Path(m.site, draftFilename)
	draft, err := ReadConfiguration(draftPath)
	haveDraft := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if haveDraft {
		// Both files are in one directory, so the sync of the second counts for the first.
		if err := m.saveDraft(change(withImplicitMetabufs(draft), name)); err != nil && !errors.Is(err, sitefile.ErrNotSynced) {
			return nil, err
		}
	}
	unsynced, err = m.saveRules(cfg)
	if err != nil && haveDraft {
		// Whoever looks for ErrNotSynced asks about storage.yaml, which is as before.
		if restore := m.saveDraft(draft); !errors.Is(restore, sitefile.ErrNotSynced) {
			err = errors.Join(err, restore)
		}
	}
	return unsynced, err
}

const removalSuffix = ".cycbuff.removing"

func bufferRemovalPath(path string) string {
	return filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".removing")
}

// recoverBufferRemovals uses the active manifest as the commit record for a
// removal that stopped between renaming the data file and deleting it.
func (m *Manager) recoverBufferRemovals(active map[string]bufferDefinition) error {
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
		if !validName(name) {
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
			return fmt.Errorf("buffer %q has both a published file and a removal marker", name)
		}
		if err := os.Rename(marker, path); err != nil {
			return err
		}
	}
	return nil
}
