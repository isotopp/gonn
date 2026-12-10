package spool

import (
	"os"

	"golang.org/x/sys/unix"
)

// The file is preallocated, so its size never changes and fdatasync skips
// the metadata flush that fsync would add.
func datasync(file *os.File) error {
	return unix.Fdatasync(int(file.Fd()))
}
