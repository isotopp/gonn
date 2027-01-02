package main

import (
	"cmp"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/faults"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/outbound"
)

// freeSpaceCheck pauses admission while a filesystem holding the article
// store, the metadata database or a peer queue has less than the minimum free
// (GONN_MIN_FREE). Admission goes on when there is a margin above the minimum, or free
// space that goes up and down around it would stop and start the site all the time.
// The sync round runs it after every round, also an idle one, so a paused
// site resumes on the first round that finds that much space everywhere.
//
// Each round it reads, for every store, the filesystem's device id and its
// free space through the fault hooks' FreeSpace, and keeps the lowest
// reading per device. A store's reading stands for its whole filesystem,
// so a space fault on one store makes its filesystem look low. Only the
// round's goroutine runs it.
type freeSpaceCheck struct {
	min     uint64
	hooks   *faults.Set
	storage string // the storage directory, with the article store and metadata.sqlite
	queues  *outbound.Service
	state   *admissionstate.Tracker

	// low has the filesystems, by their device, that had too little in the last round, or
	// when they were last read.
	low map[uint64]filesystemSpace
	// devices has the filesystem of each store when it was last found.
	devices map[string]uint64
	// unknown holds the stores whose last reading failed, so that a
	// failing reading is logged once until it succeeds again.
	unknown map[string]bool
}

// filesystemSpace is the lowest free space read on one filesystem. dir
// names it: the directory of the first store found on it.
type filesystemSpace struct {
	device uint64
	dir    string
	free   uint64
	old    bool // It cannot be read now, and free is from an earlier round.
}

func newFreeSpaceCheck(min int64, hooks *faults.Set, storageDir string, queues *outbound.Service, state *admissionstate.Tracker) *freeSpaceCheck {
	return &freeSpaceCheck{
		min: uint64(min), hooks: hooks, storage: storageDir,
		queues: queues, state: state, devices: map[string]uint64{}, unknown: map[string]bool{},
	}
}

// run checks every filesystem once and sets or clears low_space.
func (c *freeSpaceCheck) run() {
	filesystems, unread := c.read()
	paused := len(c.low) > 0
	if low := c.tooLow(filesystems, unread); len(low) > 0 {
		least := slices.MinFunc(low, func(a, b filesystemSpace) int { return cmp.Compare(a.free, b.free) })
		c.state.SetLowSpace("low free space: "+c.describe(low, true), least.free, enoughAfter(c.min))
	} else if paused {
		c.state.ClearLowSpace("enough free space: " + c.describe(filesystems, false))
	}
}

// tooLow returns the filesystems with less than the minimum, and those that had less
// and do not have the margin yet. One that had less and is among the unread devices still
// counts: nothing shows that it has enough now.
func (c *freeSpaceCheck) tooLow(filesystems []filesystemSpace, unread []uint64) []filesystemSpace {
	var low []filesystemSpace
	devices := map[uint64]filesystemSpace{}
	add := func(space filesystemSpace) {
		low = append(low, space)
		devices[space.device] = space
	}
	for _, space := range filesystems {
		if _, was := c.low[space.device]; space.free < c.min || was && space.free < enoughAfter(c.min) {
			add(space)
		}
	}
	for _, device := range unread {
		if space, was := c.low[device]; was {
			space.old = true
			add(space)
		}
	}
	c.low = devices
	return low
}

// enoughAfter is how much must be free for admission to go on, once less than the
// minimum was: 5 % more, or 100 MiB if that is more.
func enoughAfter(minimum uint64) uint64 { return minimum + max(minimum/20, 100<<20) }

// read returns the free space of every distinct filesystem holding a
// store. A store whose reading fails is left out and logged once. For a queue
// it reads the directory of all queues, as a queue without articles has none.
// unread has the devices that no store could read, each once.
func (c *freeSpaceCheck) read() (filesystems []filesystemSpace, unread []uint64) {
	type store struct{ name, path, dir string }
	stores := []store{
		{admissionstate.ArticlesStore, filepath.Join(c.storage, articles.Dirname), c.storage},
		{admissionstate.MetadataStore, filepath.Join(c.storage, metadata.Filename), c.storage},
	}
	for _, q := range c.queues.OpenQueues() {
		dir := filepath.Join(c.storage, outbound.QueueDir)
		stores = append(stores, store{admissionstate.QueueStore(q.Peer), dir, dir})
	}
	for _, store := range stores {
		device, free, err := c.reading(store.name, store.path)
		if err == nil {
			c.devices[store.name] = device
		} else if last, known := c.devices[store.name]; known && !slices.Contains(unread, last) {
			unread = append(unread, last)
		}
		if err != nil {
			if !c.unknown[store.name] {
				c.unknown[store.name] = true
				slog.Warn("free space unknown", "store", store.name, "path", store.path, "error", err)
			}
			continue
		}
		delete(c.unknown, store.name)
		found := false
		for i := range filesystems {
			if filesystems[i].device == device {
				filesystems[i].free = min(filesystems[i].free, free)
				found = true
				break
			}
		}
		if !found {
			filesystems = append(filesystems, filesystemSpace{device: device, dir: store.dir, free: free})
		}
	}
	unread = slices.DeleteFunc(unread, func(device uint64) bool {
		return slices.ContainsFunc(filesystems, func(space filesystemSpace) bool { return space.device == device })
	})
	return filesystems, unread
}

func (c *freeSpaceCheck) reading(store, path string) (device, free uint64, err error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, 0, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, fmt.Errorf("no device id for %s", path)
	}
	free, err = c.hooks.FreeSpace(store, path)
	return uint64(st.Dev), free, err // Dev is an int32 on Darwin.
}

// freeSpaceOf returns the free space of the storage directory's filesystem.
func freeSpaceOf(hooks *faults.Set, storageDir string) (uint64, error) {
	return hooks.FreeSpace(admissionstate.ArticlesStore, storageDir)
}

// roomFor returns how many bytes can be written to the storage directory before
// gonn takes no more articles.
func roomFor(hooks *faults.Set, storageDir string, minimum int64) (int64, error) {
	free, err := freeSpaceOf(hooks, storageDir)
	return int64(min(free, math.MaxInt64)) - keptFree(minimum), err
}

// keptFree is how much of the disk has to stay free, or gonn takes no more articles.
// The article store stops at 10 MB whatever the minimum is.
func keptFree(minimum int64) int64 { return max(minimum, 10<<20) }

// describe lists the filesystems with their free space and the minimum,
// for the log and the admission line.
func (c *freeSpaceCheck) describe(filesystems []filesystemSpace, below bool) string {
	parts := make([]string, len(filesystems))
	for i, space := range filesystems {
		parts[i] = space.dir + " has " + formatBytes(space.free) + " free"
		if space.old {
			parts[i] = space.dir + " had " + formatBytes(space.free) + " free and cannot be read now"
		}
	}
	relation, limit := "minimum", c.min
	if below {
		relation = "below"
		if !slices.ContainsFunc(filesystems, func(space filesystemSpace) bool { return space.free < c.min }) {
			relation, limit = "gonn goes on at", enoughAfter(c.min)
		}
	}
	return strings.Join(parts, ", ") + ", " + relation + " " + formatBytes(limit)
}

// formatBytes writes a size in the largest binary unit it reaches, with
// at most one decimal.
func formatBytes(bytes uint64) string {
	for _, unit := range []struct {
		size uint64
		name string
	}{{1 << 40, "TiB"}, {1 << 30, "GiB"}, {1 << 20, "MiB"}, {1 << 10, "KiB"}} {
		if bytes >= unit.size {
			value := fmt.Sprintf("%.1f", float64(bytes)/float64(unit.size))
			return strings.TrimSuffix(value, ".0") + " " + unit.name
		}
	}
	return fmt.Sprintf("%d bytes", bytes)
}
