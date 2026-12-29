package headerfile

import (
	"os"

	"golang.org/x/sys/unix"
)

func evictFile(file *os.File, _ []byte) error {
	if err := file.Sync(); err != nil { // Only clean pages are dropped.
		return err
	}
	return unix.Fadvise(int(file.Fd()), 0, 0, unix.FADV_DONTNEED)
}
