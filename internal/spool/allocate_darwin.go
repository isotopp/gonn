package spool

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func allocate(file *os.File, size int64) error {
	request := unix.Fstore_t{Flags: unix.F_ALLOCATEALL, Posmode: unix.F_PEOFPOSMODE, Length: size}
	err := unix.FcntlFstore(file.Fd(), unix.F_PREALLOCATE, &request)
	if errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.EINVAL) {
		return allocateByWrite(file, size)
	}
	if err != nil {
		return err
	}
	return file.Truncate(size)
}
