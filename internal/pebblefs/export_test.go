package pebblefs

import "github.com/cockroachdb/pebble/v2/vfs"

// FS returns the filesystem that Pebble sees, for what Pebble never does or
// does too rarely to wait for.
func (d *Disk) FS() vfs.FS { return &diskFS{base: d.base, disk: d} }

// Stop lets nothing more reach the disk, as if the process had been killed.
func (d *Disk) Stop() { d.stop() }
