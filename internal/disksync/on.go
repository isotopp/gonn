//go:build !gonnnosync

package disksync

import "os"

// Enabled reports whether this build syncs to disk.
const Enabled = true

// Synchronous is the SQLite pragma with which the databases open. In WAL
// mode NORMAL syncs at checkpoints, not at each commit.
const Synchronous = "synchronous(NORMAL)"

// File flushes a file or directory, its metadata included. On macOS this is
// F_FULLFSYNC, which also flushes the drive's write cache, as fsync does on
// Linux.
func File(file *os.File) error { return file.Sync() }

// Data flushes a file's data and what reading it back needs. It uses the
// platform's cheapest call that reaches stable storage.
func Data(file *os.File) error { return datasync(file) }
