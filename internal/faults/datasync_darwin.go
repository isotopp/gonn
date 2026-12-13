//go:build gonnfaults

package faults

import "os"

// datasync is the cycbuffs' and databases' own sync: os.File.Sync issues
// F_FULLFSYNC on Darwin.
func datasync(file *os.File) error {
	return file.Sync()
}
