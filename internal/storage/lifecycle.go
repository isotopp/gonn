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

// Retire takes the cycbuff name, which is buffer, out of its metabuf's
// rotation. It refuses to retire the last active member of a metabuf that
// an active rule names. When the buffer was the current member, the next
// active member becomes current before Retire returns. The caller holds
// the lock and has checked that no sync is in progress.
func (m *Manager) Retire(ctx context.Context, name string, buffer *Buffer) error {
	if err := m.active.Config.checkRetirement(name); err != nil {
		return err
	}
	if err := m.markRetired(name, buffer); err != nil {
		return err
	}
	// The gate is released: filings take the turn lock before the gate.
	if metabuf := m.active.MetabufOf(name); metabuf != "" {
		if err := m.rotation.leave(ctx, m.active, metabuf, name); err != nil {
			return fmt.Errorf("retired cycbuff %s, but could not switch metabuf %s to its next member: %w", name, metabuf, err)
		}
	}
	return nil
}

// MarkAutoRemove marks a retired cycbuff for automatic removal, in the
// active configuration and in a pending proposal alike. The caller holds
// the lock.
func (m *Manager) MarkAutoRemove(name string) error {
	cfg := markBufferAutoRemove(m.active.Config, name)
	if err := m.publishBufferChange(cfg, markBufferAutoRemove, name); err != nil {
		return err
	}
	m.active.Config = cfg
	return nil
}

// markRetired publishes the retirement under the buffer's gate, so no filing
// appends to the cycbuff once it returns.
func (m *Manager) markRetired(name string, buffer *Buffer) error {
	buffer.writers.Lock()
	defer buffer.writers.Unlock()
	if buffer.retired {
		return fmt.Errorf("cycbuff %q is already retired", name)
	}
	cfg := markBufferRetired(m.active.Config, name)
	if err := m.publishBufferChange(cfg, markBufferRetired, name); err != nil {
		return err
	}
	buffer.retired = true
	m.active.Config = cfg
	return nil
}

// DeleteBuffer removes a cycbuff that is ready for removal through the
// crash-safe path: rename the data file to its removal marker, publish the
// configuration without the cycbuff, then delete the marker. Startup
// recovery finishes or undoes a removal that stopped in between. The caller
// holds the lock and the buffer's gate (Buffer.Lock), and has checked that
// no article references the buffer.
func (m *Manager) DeleteBuffer(name string, buffer *Buffer) error {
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
	if err := syncDirectory(m.dir); err != nil {
		return errors.Join(err, os.Rename(marker, path))
	}

	cfg := removeNamedBuffer(m.active.Config, name)
	if err := m.publishBufferChange(cfg, removeNamedBuffer, name); err != nil {
		return errors.Join(err, os.Rename(marker, path))
	}
	next := maps.Clone(m.active.Buffers)
	delete(next, name)
	m.active.Buffers, m.active.Config = next, cfg
	// Keep the data file recoverable until the manifest change is durable.
	if err := syncDirectory(m.site); err != nil {
		return errors.Join(fmt.Errorf("confirm cycbuff removal in the active manifest: %w", err), buffer.Close())
	}
	if err := errors.Join(buffer.Close(), os.Remove(marker)); err != nil {
		return fmt.Errorf("removed cycbuff %q from configuration but could not finish deleting its file: %w", name, err)
	}
	return nil
}

// FindBuffer returns the active cycbuff named by the only argument. The
// caller holds the lock.
func (m *Manager) FindBuffer(args []string) (*Buffer, error) {
	if len(args) != 1 {
		return nil, errors.New("expected a cycbuff name")
	}
	buffer := m.active.Buffers[args[0]]
	if buffer == nil {
		return nil, fmt.Errorf("unknown cycbuff %q", args[0])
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
			index := BufferIndex(cfg.Buffers, member)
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

// BufferIndex returns the index of the cycbuff name in settings, or -1.
func BufferIndex(settings []BufferSettings, name string) int {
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
	if index := BufferIndex(next.Buffers, name); index >= 0 {
		change(&next.Buffers[index])
	}
	return next
}

// removeNamedBuffer drops a cycbuff and its metabuf membership. The metabuf
// stays, possibly without members.
func removeNamedBuffer(cfg Configuration, name string) Configuration {
	next := cloneConfiguration(cfg)
	if index := BufferIndex(next.Buffers, name); index >= 0 {
		next.Buffers = slices.Delete(next.Buffers, index, index+1)
	}
	for i, metabuf := range next.Metabufs {
		next.Metabufs[i].Members = slices.DeleteFunc(metabuf.Members, func(member string) bool { return member == name })
	}
	return next
}

func (m *Manager) publishBufferChange(cfg Configuration, change func(Configuration, string) Configuration, name string) error {
	draftPath := sitefile.Path(m.site, draftFilename)
	draft, err := ReadConfiguration(draftPath)
	haveDraft := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if haveDraft {
		if err := m.saveDraft(change(withImplicitMetabufs(draft), name)); err != nil {
			return err
		}
	}
	if err := sitefile.ReplaceYAML(sitefile.Path(m.site, rulesFilename), cfg); err != nil {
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
			return fmt.Errorf("cycbuff %q has both a published file and a removal marker", name)
		}
		if err := os.Rename(marker, path); err != nil {
			return err
		}
	}
	return nil
}
