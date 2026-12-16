package tests

import (
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/unix"
)

// evictFile asks the system to drop its cached pages of a file. macOS has no
// posix_fadvise, but msync with MS_INVALIDATE on a mapping of the file does
// it, for the pages that other processes read too.
func evictFile(file *os.File, mapped []byte) error {
	return unix.Msync(mapped, unix.MS_SYNC|unix.MS_INVALIDATE)
}

// diskBytesRead returns how many bytes a process has read from the disk, and
// not from the file cache.
func diskBytesRead(pid int) (uint64, error) {
	const (
		callPidRusage = 9 // PROC_INFO_CALL_PIDRUSAGE
		flavor        = 2 // RUSAGE_INFO_V2
	)
	// struct rusage_info_v2: 16 bytes of UUID, then 18 counters, of which
	// ri_diskio_bytesread is the 17th.
	var info struct {
		uuid     [16]byte
		counters [18]uint64
	}
	_, _, errno := unix.Syscall6(unix.SYS_PROC_INFO, callPidRusage, uintptr(pid), flavor, 0, uintptr(unsafe.Pointer(&info)), 0)
	runtime.KeepAlive(&info)
	if errno != 0 {
		return 0, errno
	}
	return info.counters[16], nil
}
