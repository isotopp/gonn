package pebblefs

import (
	"errors"
	"fmt"
	"io/fs"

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
	return opts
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
