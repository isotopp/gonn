package spool

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func allocate(file *os.File, size int64) error {
	err := unix.Fallocate(int(file.Fd()), 0, 0, size)
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EOPNOTSUPP) {
		return allocateByWrite(file, size)
	}
	return err
}
