//go:build gonnnosync

package disksync

import "os"

// Enabled reports whether this build syncs to disk.
const Enabled = false

// Synchronous is the SQLite pragma with which the databases open. OFF never
// syncs, whatever fullfsync and checkpoint_fullfsync say.
const Synchronous = "synchronous(OFF)"

// File flushes nothing. It still fails on a closed file, as a sync would.
func File(file *os.File) error {
	_, err := file.Stat()
	return err
}

// Data flushes nothing. It still fails on a closed file, as a sync would.
func Data(file *os.File) error { return File(file) }
