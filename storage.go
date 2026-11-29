package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"

	"gonn/internal/groups"
	"gonn/internal/spool"
)

type activeStorage struct {
	config  storageConfiguration
	rules   []groups.StorageRule
	buffers map[string]*spool.Buffer
}

type storageManager struct {
	site, dir string
	active    activeStorage // Published under controlServer.mu.
	syncing   bool
}

func openStorage(site, dir string) (*storageManager, error) {
	manager := &storageManager{site: site, dir: dir}
	cfg, err := manager.readActive()
	if err != nil {
		return nil, err
	}
	capacities, err := bufferCapacities(cfg.Buffers)
	if err != nil {
		return nil, err
	}
	rules, err := compileStorageRules(cfg.Rules, capacities)
	if err != nil {
		return nil, err
	}
	manager.active = activeStorage{config: cfg, rules: rules, buffers: make(map[string]*spool.Buffer, len(capacities))}
	for _, entry := range cfg.Buffers {
		buffer, err := openStorageBuffer(manager.bufferPath(entry.Name), capacities[entry.Name])
		if err != nil {
			_ = manager.close()
			return nil, err
		}
		manager.active.buffers[entry.Name] = buffer
		removePublishedBufferLink(manager.bufferPath(entry.Name))
	}
	return manager, nil
}

func (m *storageManager) readActive() (storageConfiguration, error) {
	cfg, err := readStorageConfiguration(sitePath(m.site, storageRulesFilename))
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
		cfg.Buffers = []storageBufferSettings{{Name: "default", Size: formatBufferCapacity(info.Size())}}
	}
	return cfg, nil
}

func (m *storageManager) reload() (activeStorage, error) {
	cfg, err := m.readActive()
	if err != nil {
		return activeStorage{}, err
	}
	if m.syncing && !equalStorageConfigurations(cfg, m.active.config) {
		return activeStorage{}, errors.New("active storage rules changed while a sync is in progress")
	}
	capacities, err := bufferCapacities(cfg.Buffers)
	if err != nil {
		return activeStorage{}, err
	}
	if len(capacities) != len(m.active.buffers) {
		return activeStorage{}, errors.New("buffer changes require storage sync")
	}
	for name, buffer := range m.active.buffers {
		if capacities[name] != buffer.Size() {
			return activeStorage{}, errors.New("buffer changes require storage sync")
		}
	}
	rules, err := compileStorageRules(cfg.Rules, capacities)
	if err != nil {
		return activeStorage{}, err
	}
	return activeStorage{config: cfg, rules: rules, buffers: m.active.buffers}, nil
}

func (m *storageManager) draft() (storageConfiguration, error) {
	cfg, err := readStorageConfiguration(sitePath(m.site, storageDraftFilename))
	if errors.Is(err, fs.ErrNotExist) {
		active := m.active.config
		return storageConfiguration{Buffers: append([]storageBufferSettings(nil), active.Buffers...), Rules: append([]storageRuleSettings(nil), active.Rules...)}, nil
	}
	return cfg, err
}

func (m *storageManager) saveDraft(cfg storageConfiguration) error {
	return replaceYAML(sitePath(m.site, storageDraftFilename), cfg)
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

func openStorageBuffer(path string, size int64) (*spool.Buffer, error) {
	buffer, err := spool.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open cycbuff %q: %w", path, err)
	}
	if buffer.Size() != size {
		_ = buffer.Close()
		return nil, fmt.Errorf("cycbuff %q has size %s, expected %s", path, formatBufferCapacity(buffer.Size()), formatBufferCapacity(size))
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
	capacities, err := bufferCapacities(cfg.Buffers)
	if err != nil {
		return nil, err
	}
	rules, err := compileStorageRules(cfg.Rules, capacities)
	if err != nil {
		return nil, err
	}

	p := &preparedStorage{next: activeStorage{config: cfg, rules: rules, buffers: maps.Clone(current.buffers)}}
	for name, buffer := range current.buffers {
		if capacities[name] != buffer.Size() {
			return nil, fmt.Errorf("existing cycbuff %q cannot be removed or resized by sync", name)
		}
	}
	for _, entry := range cfg.Buffers {
		if _, exists := p.next.buffers[entry.Name]; exists {
			continue
		}
		addition, err := prepareBuffer(m.bufferPath(entry.Name), capacities[entry.Name])
		if err != nil {
			return nil, errors.Join(err, p.discard())
		}
		p.next.buffers[entry.Name] = addition.buffer
		p.additions = append(p.additions, addition)
	}
	if len(p.additions) != 0 {
		// Persist all buffer links before publishing a manifest that uses them.
		dir, err := os.Open(m.dir)
		if err != nil {
			return nil, errors.Join(err, p.discard())
		}
		if err := errors.Join(dir.Sync(), dir.Close()); err != nil {
			return nil, errors.Join(err, p.discard())
		}
	}
	return p, nil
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

func prepareBuffer(path string, size int64) (pendingBuffer, error) {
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
	buffer, err := openStorageBuffer(staged, size)
	if err != nil && finalInfo == nil && errors.Is(err, spool.ErrInvalidFile) {
		// An interrupted allocation can leave only the temporary file. Retry
		// under the same reserved name without adopting an unrelated final file.
		if removeErr := os.Remove(staged); removeErr != nil {
			return pendingBuffer{}, errors.Join(err, removeErr)
		}
		if createErr := spool.Create(staged, size); createErr != nil {
			return pendingBuffer{}, createErr
		}
		buffer, err = openStorageBuffer(staged, size)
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
