package pebblefs

import (
	"errors"
	"fmt"
	"io/fs"
	"syscall"

	"github.com/cockroachdb/pebble/v2"
	"github.com/cockroachdb/pebble/v2/vfs"
)

// format is the newest format the database may have. From the next one on,
// FormatWALSyncChunks, Pebble notes in the log how far it has synced it. It
// takes a skipped sync for a made one, so the note is wrong. After a power
// loss Pebble then takes the missing end of the log for damage, and refuses
// to open the database.
const format = pebble.FormatColumnarBlocks

// configure returns a copy of opts with the settings the Disk depends on.
func (d *Disk) configure(opts *pebble.Options) *pebble.Options {
	opts = opts.Clone()
	opts.FS = &diskFS{base: d.base, disk: d}
	opts.FormatMajorVersion = format

	// Pebble would start writing out a table after every 512 KiB, to spread
	// the load. On macOS, and on Linux except on ext4, that is a full sync
	// each time. This is larger than any table, so only the sync at the end
	// of a table is left.
	opts.BytesPerSync = 1 << 30
	opts.WALBytesPerSync = 0

	// A commit must wait for the log, the log must be synced when it is
	// closed, and there must be one log, in the directory whose free space
	// is watched. A minimum interval between syncs would delay commits.
	opts.DisableWAL = false
	opts.NoSyncOnClose = false
	opts.WALFailover = nil
	opts.WALDir = ""
	opts.WALMinSyncInterval = nil

	var listener pebble.EventListener
	if opts.EventListener != nil {
		listener = *opts.EventListener // a copy: the caller may use it again
	}
	logger := opts.Logger
	if logger == nil {
		logger = pebble.DefaultLogger
	}
	listener.EnsureDefaults(logger) // as Pebble would
	pass := listener.BackgroundError
	listener.BackgroundError = func(err error) {
		d.backgroundError(err)
		pass(err)
	}
	end := listener.CompactionEnd
	listener.CompactionEnd = func(info pebble.CompactionInfo) {
		var files *givenUp
		switch {
		case info.Err == nil:
			d.compactions.succeeded()
		case errors.As(info.Err, &files) && lack("open", files.err) != ErrFull:
			// It could not create a table, which is noted already, or not open
			// one that it was to read.
			_ = d.compactions.failed(lack("open", files.err), files.err)
		}
		end(info)
	}
	flushed := listener.FlushEnd
	listener.FlushEnd = func(info pebble.FlushInfo) {
		if info.Err == nil {
			d.flushStarved.Store(false)
		}
		flushed(info)
	}
	stallBegin, stallEnd := listener.WriteStallBegin, listener.WriteStallEnd
	listener.WriteStallBegin = func(info pebble.WriteStallBeginInfo) {
		d.compactions.stalled.Add(1)
		stallBegin(info)
	}
	listener.WriteStallEnd = func() {
		d.compactions.stalled.Add(-1)
		stallEnd()
	}
	opts.EventListener = &listener
	return opts
}

// backgroundError makes the disk fail when a flush or a compaction has, or
// the reading of a table's statistics. Errors of writing are not among these:
// they never reach Pebble, except that a table was given up because there is no
// space or no file descriptor, and that counts as a cancelled compaction.
// Pebble may hold its lock here.
//
// Two errors say nothing about the disk. Pebble cancels a compaction when a
// change of the tables overtakes it. And when gonn has too many files open,
// Pebble cannot open a table, but succeeds when it tries again. A third,
// that the free space cannot be read, is kept from Pebble by GetDiskUsage.
// Closing the database cancels nothing: Pebble waits for what is running.
func (d *Disk) backgroundError(err error) {
	for _, harmless := range []error{pebble.ErrCancelledCompaction, syscall.EMFILE, syscall.ENFILE} {
		if errors.Is(err, harmless) {
			return
		}
	}
	d.fail("flush or compact", d.path, err)
}

// checkFormat refuses a database that is too new. Pebble never takes a
// database back to an older format, and would open it as it is.
func checkFormat(base vfs.FS, path string) error {
	if _, err := base.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	desc, err := pebble.Peek(path, base)
	if err != nil {
		return fmt.Errorf("read the format of %s: %w", path, err)
	}
	if desc.FormatMajorVersion > format {
		return fmt.Errorf("%s has the Pebble format %d, and gonn can use only formats up to %d: "+
			"newer ones cannot be recovered after a power loss the way gonn syncs them. "+
			"Another version of gonn or another program has converted it",
			path, desc.FormatMajorVersion, format)
	}
	return nil
}
