package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"sync"

	"gonn/internal/groups"
	"gonn/internal/sitefile"
	"gonn/internal/spool"
)

type activeStorage struct {
	config  storageConfiguration
	rules   []groups.StorageRule
	buffers map[string]*storageBuffer
	// generation counts the syncs that published this snapshot's
	// membership. A filing whose snapshot is older than the turn of its
	// metabuf retries with a newer one.
	generation uint64
}

// storageBuffer fences each spool append and its metadata filing against
// operator lifecycle changes and expiry. Filings hold the gate shared, so
// they can run concurrently and share metadata transactions. Lifecycle
// changes and expiry pages hold it exclusively. The gate never acquires
// server.mu.
type storageBuffer struct {
	*spool.Buffer
	writers sync.RWMutex
	retired bool // Written under writers and controlServer.mu.
}

func (b *storageBuffer) beginWrite() (func(), bool) {
	b.writers.RLock()
	if b.retired {
		b.writers.RUnlock()
		return nil, false
	}
	return sync.OnceFunc(b.writers.RUnlock), true
}

type storageManager struct {
	site, dir string
	options   spool.Options
	active    activeStorage // Published under controlServer.mu.
	syncing   bool
}

func openStorage(site, dir string, options spool.Options) (*storageManager, error) {
	manager := &storageManager{site: site, dir: dir, options: options}
	cfg, err := manager.readActive()
	if err != nil {
		return nil, err
	}
	layout, err := compileStorage(cfg)
	if err != nil {
		return nil, err
	}
	definitions := layout.buffers
	if err := manager.recoverBufferRemovals(definitions); err != nil {
		return nil, err
	}
	manager.active = activeStorage{config: cfg, rules: layout.rules, buffers: make(map[string]*storageBuffer, len(definitions))}
	for _, entry := range cfg.Buffers {
		definition := definitions[entry.Name]
		buffer, err := openStorageBuffer(manager.bufferPath(entry.Name), definition.size, options)
		if err != nil {
			_ = manager.close()
			return nil, err
		}
		manager.active.buffers[entry.Name] = &storageBuffer{Buffer: buffer, retired: definition.retired}
		removePublishedBufferLink(manager.bufferPath(entry.Name))
	}
	return manager, nil
}

func (m *storageManager) readActive() (storageConfiguration, error) {
	cfg, err := readStorageConfiguration(sitefile.Path(m.site, storageRulesFilename))
	if errors.Is(err, fs.ErrNotExist) {
		cfg, err = defaultStorageConfiguration(), nil
	}
	if err != nil {
		return cfg, err
	}
	if cfg.Buffers == nil {
		info, err := os.Stat(m.bufferPath("default"))
		if err != nil {
			return cfg, err
		}
		cfg.Buffers = []storageBufferSettings{{Name: "default", Size: sitefile.FormatCapacity(info.Size())}}
	}
	return withImplicitMetabufs(cfg), nil
}

func (m *storageManager) reload() (activeStorage, error) {
	cfg, err := m.readActive()
	if err != nil {
		return activeStorage{}, err
	}
	if m.syncing && !equalStorageConfigurations(cfg, m.active.config) {
		return activeStorage{}, errors.New("active storage rules changed while a sync is in progress")
	}
	layout, err := compileStorage(cfg)
	if err != nil {
		return activeStorage{}, err
	}
	if len(layout.buffers) != len(m.active.buffers) {
		return activeStorage{}, errors.New("buffer changes require storage commands")
	}
	for name, buffer := range m.active.buffers {
		if layout.buffers[name] != (bufferDefinition{size: buffer.Size(), retired: buffer.retired}) {
			return activeStorage{}, errors.New("buffer changes require storage commands")
		}
	}
	if !equalMetabufs(cfg.Metabufs, m.active.config.Metabufs) {
		return activeStorage{}, errors.New("metabuf changes require storage sync")
	}
	return activeStorage{config: cfg, rules: layout.rules, buffers: m.active.buffers, generation: m.active.generation}, nil
}

func (m *storageManager) draft() (storageConfiguration, error) {
	cfg, err := readStorageConfiguration(sitefile.Path(m.site, storageDraftFilename))
	if errors.Is(err, fs.ErrNotExist) {
		return cloneStorageConfiguration(m.active.config), nil
	}
	if err != nil {
		return cfg, err
	}
	return withImplicitMetabufs(cfg), nil
}

func (m *storageManager) saveDraft(cfg storageConfiguration) error {
	return sitefile.ReplaceYAML(sitefile.Path(m.site, storageDraftFilename), withImplicitMetabufs(cfg))
}

func (m *storageManager) bufferPath(name string) string {
	return filepath.Join(m.dir, name+".cycbuff")
}

func (m *storageManager) close() error {
	var errs []error
	for _, buffer := range m.active.buffers {
		errs = append(errs, buffer.Close())
	}
	return errors.Join(errs...)
}

func openStorageBuffer(path string, size int64, options spool.Options) (*spool.Buffer, error) {
	buffer, err := spool.OpenWithOptions(path, options)
	if err != nil {
		return nil, fmt.Errorf("open cycbuff %q: %w", path, err)
	}
	if buffer.Size() != size {
		_ = buffer.Close()
		return nil, fmt.Errorf("cycbuff %q has size %s, expected %s", path, sitefile.FormatCapacity(buffer.Size()), sitefile.FormatCapacity(size))
	}
	return buffer, nil
}

type pendingBuffer struct {
	buffer        *spool.Buffer
	staged, final string
}

type preparedStorage struct {
	next      activeStorage
	additions []pendingBuffer
}

func (m *storageManager) prepare(cfg storageConfiguration, current activeStorage) (*preparedStorage, error) {
	layout, err := compileStorage(cfg)
	if err != nil {
		return nil, err
	}
	definitions := layout.buffers

	p := &preparedStorage{next: activeStorage{config: cfg, rules: layout.rules, buffers: maps.Clone(current.buffers), generation: current.generation + 1}}
	for name, buffer := range current.buffers {
		if definitions[name] != (bufferDefinition{size: buffer.Size(), retired: buffer.retired}) {
			return nil, fmt.Errorf("storage sync cannot remove, resize, or change the retirement of cycbuff %q", name)
		}
	}
	for _, entry := range cfg.Buffers {
		if _, exists := p.next.buffers[entry.Name]; exists {
			continue
		}
		if entry.Retired {
			err := fmt.Errorf("new cycbuff %q cannot be retired before activation", entry.Name)
			return nil, errors.Join(err, p.discard())
		}
		addition, err := m.prepareBuffer(m.bufferPath(entry.Name), definitions[entry.Name].size)
		if err != nil {
			return nil, errors.Join(err, p.discard())
		}
		p.next.buffers[entry.Name] = &storageBuffer{Buffer: addition.buffer}
		p.additions = append(p.additions, addition)
	}
	if len(p.additions) != 0 {
		// Persist all buffer links before publishing a manifest that uses them.
		if err := syncStorageDirectory(m.dir); err != nil {
			return nil, errors.Join(err, p.discard())
		}
	}
	return p, nil
}

func syncStorageDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

func stagedBufferPath(path string) string {
	return filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".pending")
}

func removePublishedBufferLink(path string) {
	staged := stagedBufferPath(path)
	stagedInfo, err := existingRegularFile(staged)
	if err != nil || stagedInfo == nil {
		return
	}
	finalInfo, err := existingRegularFile(path)
	if err != nil || finalInfo == nil || !os.SameFile(finalInfo, stagedInfo) {
		return
	}
	if err := os.Remove(staged); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("remove published cycbuff staging link", "path", staged, "error", err)
	}
}

func (m *storageManager) prepareBuffer(path string, size int64) (pendingBuffer, error) {
	staged := stagedBufferPath(path)
	finalInfo, err := existingRegularFile(path)
	if err != nil {
		return pendingBuffer{}, err
	}
	stagedInfo, err := existingRegularFile(staged)
	if err != nil {
		return pendingBuffer{}, err
	}
	if finalInfo != nil && (stagedInfo == nil || !os.SameFile(finalInfo, stagedInfo)) {
		return pendingBuffer{}, fmt.Errorf("cycbuff path %s already exists", path)
	}
	if stagedInfo == nil {
		if err := spool.Create(staged, size); err != nil {
			return pendingBuffer{}, err
		}
	}
	buffer, err := openStorageBuffer(staged, size, m.options)
	if err != nil && finalInfo == nil && errors.Is(err, spool.ErrInvalidFile) {
		// An interrupted allocation can leave only the temporary file. Retry
		// under the same reserved name without adopting an unrelated final file.
		if removeErr := os.Remove(staged); removeErr != nil {
			return pendingBuffer{}, errors.Join(err, removeErr)
		}
		if createErr := spool.Create(staged, size); createErr != nil {
			return pendingBuffer{}, createErr
		}
		buffer, err = openStorageBuffer(staged, size, m.options)
	}
	if err != nil {
		return pendingBuffer{}, err
	}
	if finalInfo == nil {
		if err := os.Link(staged, path); err != nil {
			return pendingBuffer{}, errors.Join(err, buffer.Close(), os.Remove(staged))
		}
	}
	return pendingBuffer{buffer: buffer, staged: staged, final: path}, nil
}

func existingRegularFile(path string) (fs.FileInfo, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err == nil && !info.Mode().IsRegular() {
		return nil, fmt.Errorf("cycbuff path %s must be a regular file", path)
	}
	return info, err
}

func (p *preparedStorage) discard() error {
	var errs []error
	for _, addition := range p.additions {
		errs = append(errs, addition.buffer.Close(), os.Remove(addition.final), os.Remove(addition.staged))
	}
	return errors.Join(errs...)
}
