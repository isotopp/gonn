//go:build !gonnnosync

package disksync

import "os"

// Plain fsync on NetBSD hands the data to the drive, but does not ask it to
// flush its write cache. fsync_range with FDISKSYNC would, but only for files
// open for writing, and not every device can do it.
func datasync(file *os.File) error {
	return file.Sync()
}
