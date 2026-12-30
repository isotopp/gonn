package storage

import "errors"

// Reload is a prepared reload of storage.yaml. It holds the Manager's lock
// until Commit or Discard, so no other storage change runs in between.
type Reload struct {
	manager *Manager
	next    Snapshot
	done    bool
}

// PrepareReload reads storage.yaml again and checks that it changes only
// what a reload may change: the rules. Buffers and metabufs change through
// the storage commands. On success it returns with the lock held; the
// caller commits or discards the reload.
func (m *Manager) PrepareReload() (*Reload, error) {
	m.mu.Lock()
	next, err := m.reload()
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}
	return &Reload{manager: m, next: next}, nil
}

// Commit publishes the reloaded configuration and releases the lock.
func (r *Reload) Commit() {
	if r.done {
		return
	}
	r.done = true
	r.manager.activate(r.next)
	r.manager.unloadedWarned = false
	r.manager.mu.Unlock()
}

// Discard releases the lock without changing storage. It does nothing
// after Commit.
func (r *Reload) Discard() {
	if r.done {
		return
	}
	r.done = true
	r.manager.mu.Unlock()
}

// reload requires mu.
func (m *Manager) reload() (Snapshot, error) {
	active := m.Active()
	cfg, err := m.readActive()
	if err != nil {
		return Snapshot{}, err
	}
	if m.syncing && !equalConfigurations(cfg, active.Config) {
		return Snapshot{}, errors.New("active storage rules changed while a sync is in progress")
	}
	layout, err := compile(cfg)
	if err != nil {
		return Snapshot{}, err
	}
	if len(layout.buffers) != len(active.Buffers) {
		return Snapshot{}, errors.New("buffer changes require storage commands")
	}
	for name, buffer := range active.Buffers {
		if layout.buffers[name] != (bufferDefinition{size: buffer.Size(), retired: buffer.retired}) {
			return Snapshot{}, errors.New("buffer changes require storage commands")
		}
	}
	if !equalMetabufs(cfg.Metabufs, active.Config.Metabufs) {
		return Snapshot{}, errors.New("metabuf changes require storage sync")
	}
	return Snapshot{Config: cfg, Rules: layout.rules, Buffers: active.Buffers, generation: active.generation}, nil
}
