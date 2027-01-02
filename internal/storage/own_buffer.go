package storage

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/isotopp/gonn/internal/sitefile"
)

var errStaged = errors.New("other storage changes are staged; carry them out first with gonn storage sync, or drop them with gonn storage discard")

// OwnBuffer is an active buffer in the metabuf of an own group (groups.IsOwn).
type OwnBuffer struct {
	Name string `json:"name"`
	Size string `json:"size"`
}

// OwnBuffers returns the active buffers that hold articles of an own group alone.
func (s Snapshot) OwnBuffers(group string) []OwnBuffer {
	if s.NoPlaceFor(group) != nil {
		return nil
	}
	var buffers []OwnBuffer
	for _, member := range s.activeMembers(group) {
		buffers = append(buffers, OwnBuffer{Name: member, Size: sitefile.FormatCapacity(s.Buffers[member].Size())})
	}
	return buffers
}

// CheckOwnBuffer returns the size of the buffer that MakeOwnBuffer would make,
// or zero if the own group has one, and changes nothing. The error is why
// MakeOwnBuffer would refuse. size is 0 for defaultSize; room says whether a
// buffer of a size fits on the disk.
func (m *Manager) CheckOwnBuffer(group string, size, defaultSize int64, room func(int64) error) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, missing, err := m.planOwnBuffer(group, size, defaultSize, room)
	return missing, err
}

// MakeOwnBuffer gives an own group a buffer in a metabuf of its name, without
// staging it, and returns its name, or "" if the group has one already. It takes
// the arguments of CheckOwnBuffer. When it fails, storage is as before,
// unless the error matches sitefile.ErrNotSynced: then the buffer is in use.
func (m *Manager) MakeOwnBuffer(ctx context.Context, group string, size, defaultSize int64, room func(int64) error) (string, error) {
	var name string
	err := m.change(ctx, func() (next, draft Configuration, err error) {
		active := m.Active().Config
		next, missing, err := m.planOwnBuffer(group, size, defaultSize, room)
		if err == nil && missing == 0 {
			err = errOwnBufferThere
		}
		if err == nil {
			name = next.Buffers[len(next.Buffers)-1].Name
		}
		return next, active, err
	})
	if errors.Is(err, errOwnBufferThere) {
		return "", nil
	}
	return name, err
}

var errOwnBufferThere = errors.New("the group has a buffer")

// planOwnBuffer requires mu. It returns the active configuration with a buffer
// for the own group added and the size of that, or zero if there is one.
func (m *Manager) planOwnBuffer(group string, size, defaultSize int64, room func(int64) error) (Configuration, int64, error) {
	active := m.Active()
	if err := active.ruleInto(group); err != nil {
		return Configuration{}, 0, err
	}
	if members := active.activeMembers(group); len(members) > 0 {
		var total int64
		for _, member := range members {
			total += active.Buffers[member].Size()
		}
		if size != 0 && size != total {
			return Configuration{}, 0, fmt.Errorf("the metabuf %s is there already, with %s; leave out the size to use it", group, sitefile.FormatCapacity(total))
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
	name := group
	for i := 2; bufferIndex(next.Buffers, name) >= 0; i++ {
		name = fmt.Sprintf("%s-%d", group, i)
	}
	next.Buffers = append(next.Buffers, BufferSettings{Name: name, Size: sitefile.FormatCapacity(size)})
	index := MetabufIndex(next.Metabufs, group)
	if index < 0 {
		index = len(next.Metabufs)
		next.Metabufs = append(next.Metabufs, MetabufSettings{Name: group})
	}
	next.Metabufs[index].Members = append(next.Metabufs[index].Members, name)
	return next, size, nil
}

// UndoOwnBuffer removes the buffer name that MakeOwnBuffer has just made, and
// the metabuf if nothing else is in it. It fails if an article is in the buffer. If the
// disk does not confirm a step, it goes on: at worst, an empty buffer is there again
// after a power failure.
func (m *Manager) UndoOwnBuffer(ctx context.Context, group, name string) error {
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
	index := MetabufIndex(active.Config.Metabufs, group)
	if index < 0 || len(active.Config.Metabufs[index].Members) > 0 || !equalConfigurations(draft, active.Config) {
		return nil
	}
	if err := m.rotation.forget(ctx, group); err != nil {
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
