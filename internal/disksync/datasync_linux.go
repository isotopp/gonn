//go:build !gonnnosync

package disksync

import (
	"os"

	"golang.org/x/sys/unix"
)

// fdatasync skips the timestamp updates that fsync would also flush. A size
// change is still flushed, because reading the data needs it.
func datasync(file *os.File) error {
	return unix.Fdatasync(int(file.Fd()))
}
