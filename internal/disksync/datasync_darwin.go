//go:build !gonnnosync

package disksync

import "os"

// os.File.Sync issues F_FULLFSYNC on Darwin, which also flushes the drive's
// write cache. Plain fsync there does not reach stable storage.
func datasync(file *os.File) error {
	return file.Sync()
}
