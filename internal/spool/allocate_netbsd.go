package spool

import "os"

// golang.org/x/sys has no posix_fallocate for NetBSD.
func allocate(file *os.File, size int64) error {
	return allocateByWrite(file, size)
}
