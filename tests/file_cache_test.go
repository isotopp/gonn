//go:build darwin || linux

package tests

import (
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

// dropFileCache makes the next reads of a file come from the disk, without
// the rights of root. It returns the file's size, and how many bytes of it
// are still in the file cache. A cache inside of the disk itself is not
// affected.
func dropFileCache(path string) (size, after int64, err error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.Size() == 0 {
		return 0, 0, err
	}
	// The mapping reads nothing: only touching it would.
	mapped, err := unix.Mmap(int(file.Fd()), 0, int(info.Size()), unix.PROT_READ, unix.MAP_SHARED)
	if err != nil {
		return 0, 0, err
	}
	defer unix.Munmap(mapped)
	if err := evictFile(file, mapped); err != nil {
		return 0, 0, err
	}
	after, err = cachedBytes(mapped)
	return info.Size(), after, err
}

// cachedBytes returns how much of a mapped file is in the file cache.
func cachedBytes(mapped []byte) (int64, error) {
	page := os.Getpagesize()
	pages := make([]byte, (len(mapped)+page-1)/page)
	if _, _, errno := unix.Syscall(unix.SYS_MINCORE, uintptr(unsafe.Pointer(&mapped[0])), uintptr(len(mapped)),
		uintptr(unsafe.Pointer(&pages[0]))); errno != 0 {
		return 0, errno
	}
	var cached int64
	for _, state := range pages {
		cached += int64(state&1) * int64(page)
	}
	return cached, nil
}
