//go:build gonnfaults

package faults

import (
	"os"

	"golang.org/x/sys/unix"
)

// datasync is the cycbuffs' and databases' own sync.
func datasync(file *os.File) error {
	return unix.Fdatasync(int(file.Fd()))
}
