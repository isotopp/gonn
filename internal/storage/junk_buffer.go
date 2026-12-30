package storage

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"gonn/internal/groups"
	"gonn/internal/sitefile"
)

var errStaged = errors.New("other storage changes are staged; carry them out first with gonn storage sync, or drop them with gonn storage discard")

// JunkBuffer is the place for articles of groups.Junk: the active buffers of its
// metabuf.
type JunkBuffer struct {
	Name string `json:"name"`
	Size string `json:"size"`
}

// JunkBuffers returns the active buffers that hold articles of groups.Junk alone.
func (s Snapshot) JunkBuffers() []JunkBuffer {
	if s.JunkOff() != nil {
		return nil
	}
	var buffers []JunkBuffer
	for _, member := range s.activeMembers(groups.Junk) {
		buffers = append(buffers, JunkBuffer{Name: member, Size: sitefile.FormatCapacity(s.Buffers[member].Size())})
	}
	return buffers
}

// CheckJunkBuffer returns the size of the buffer that MakeJunkBuffer would make,
// or zero if the group junk has one, and changes nothing. The error is why
// MakeJunkBuffer would refuse. size is 0 for defaultSize; room says whether a
// buffer of a size fits on the disk.
func (m *Manager) CheckJunkBuffer(size, defaultSize int64, room func(int64) error) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, missing, err := m.planJunkBuffer(size, defaultSize, room)
	return missing, err
}

// MakeJunkBuffer gives the group junk a buffer in a metabuf of its own, without
// staging it, and returns its name, or "" if junk has one already. It takes the
// arguments of CheckJunkBuffer. When it fails, storage is as before, unless the
// error matches sitefile.ErrNotSynced: then the buffer is in use.
func (m *Manager) MakeJunkBuffer(ctx context.Context, size, defaultSize int64, room func(int64) error) (string, error) {
	var name string
	err := m.change(ctx, func() (next, draft Configuration, err error) {
		active := m.Active().Config
		next, missing, err := m.planJunkBuffer(size, defaultSize, room)
		if err == nil && missing == 0 {
			err = errJunkBufferThere
		}
		if err == nil {
			name = next.Buffers[len(next.Buffers)-1].Name
		}
		return next, active, err
	})
	if errors.Is(err, errJunkBufferThere) {
		return "", nil
	}
	return name, err
}

var errJunkBufferThere = errors.New("the group junk has a buffer")

// planJunkBuffer requires mu. It returns the active configuration with a buffer
// for the group junk added and the size of that, or zero if there is one.
func (m *Manager) planJunkBuffer(size, defaultSize int64, room func(int64) error) (Configuration, int64, error) {
	active := m.Active()
	if err := active.junkRule(); err != nil {
		return Configuration{}, 0, err
	}
	if members := active.activeMembers(groups.Junk); len(members) > 0 {
		var total int64
		for _, member := range members {
			total += active.Buffers[member].Size()
		}
		if size != 0 && size != total {
			return Configuration{}, 0, fmt.Errorf("the metabuf junk is there already, with %s; leave out the size to use it", sitefile.FormatCapacity(total))
		}
		return active.Config, 0, nil
	}
	draft, err := m.editDraft()
	if err != nil {
		return Configuration{}, 0, err
	}
	if !equalConfigurations(draft, active.Config) {
		return Configuration{}, 0, errStaged
	}
	if size == 0 {
		size = defaultSize
	}
	if err := room(size); err != nil {
		return Configuration{}, 0, err
	}
	next := cloneConfiguration(active.Config)
	// A buffer that was retired keeps the name until it is removed.
	name := groups.Junk
	for i := 2; bufferIndex(next.Buffers, name) >= 0; i++ {
		name = fmt.Sprintf("%s-%d", groups.Junk, i)
	}
	next.Buffers = append(next.Buffers, BufferSettings{Name: name, Size: sitefile.FormatCapacity(size)})
	index := MetabufIndex(next.Metabufs, groups.Junk)
	if index < 0 {
		index = len(next.Metabufs)
		next.Metabufs = append(next.Metabufs, MetabufSettings{Name: groups.Junk})
	}
	next.Metabufs[index].Members = append(next.Metabufs[index].Members, name)
	return next, size, nil
}

// UndoJunkBuffer removes the buffer name that MakeJunkBuffer has just made, and
// the metabuf if nothing else is in it. It fails if an article is in the buffer. If the
// disk does not confirm a step, it goes on: at worst, an empty buffer is there again
// after a power failure.
func (m *Manager) UndoJunkBuffer(ctx context.Context, name string) error {
	if _, err := m.RetireBuffer(ctx, []string{name}); err != nil && !errors.Is(err, sitefile.ErrNotSynced) {
		return err
	}
	if _, err := m.RemoveBuffer(ctx, []string{name}); err != nil && !errors.Is(err, sitefile.ErrNotSynced) {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	draft, err := m.editDraft()
	if err != nil {
		return err
	}
	active := m.Active()
	index := MetabufIndex(active.Config.Metabufs, groups.Junk)
	if index < 0 || len(active.Config.Metabufs[index].Members) > 0 || !equalConfigurations(draft, active.Config) {
		return nil
	}
	if err := m.rotation.forget(ctx, groups.Junk); err != nil {
		return err
	}
	cfg := cloneConfiguration(active.Config)
	cfg.Metabufs = slices.Delete(cfg.Metabufs, index, index+1)
	if _, err := m.saveRules(cfg); err != nil {
		return err
	}
	active.Config = cfg
	m.activate(active)
	return nil
}
