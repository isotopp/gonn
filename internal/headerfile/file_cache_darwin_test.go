package headerfile

import (
	"os"

	"golang.org/x/sys/unix"
)

func evictFile(_ *os.File, mapped []byte) error {
	return unix.Msync(mapped, unix.MS_SYNC|unix.MS_INVALIDATE)
}
