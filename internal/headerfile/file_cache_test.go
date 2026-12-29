//go:build darwin || linux

package headerfile

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

// dropFileCache makes the next reads of a file come from the disk, as the
// function of this name in tests/file_cache_test.go does.
func dropFileCache(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	mapped, err := unix.Mmap(int(file.Fd()), 0, int(info.Size()), unix.PROT_READ, unix.MAP_SHARED)
	if err != nil {
		return err
	}
	defer unix.Munmap(mapped)
	if err := evictFile(file, mapped); err != nil {
		return err
	}
	page := os.Getpagesize()
	pages := make([]byte, (len(mapped)+page-1)/page)
	if _, _, errno := unix.Syscall(unix.SYS_MINCORE, uintptr(unsafe.Pointer(&mapped[0])), uintptr(len(mapped)),
		uintptr(unsafe.Pointer(&pages[0]))); errno != 0 {
		return errno
	}
	cached := 0
	for _, state := range pages {
		cached += int(state & 1)
	}
	if cached > len(pages)/1000 {
		return fmt.Errorf("%d of %d pages of %s are still in the file cache", cached, len(pages), path)
	}
	return nil
}
