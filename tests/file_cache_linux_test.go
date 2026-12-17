package tests

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// evictFile asks the system to drop its cached pages of a file. Linux keeps
// the pages that some process has mapped, but gonn maps neither its buffers
// nor its databases.
func evictFile(file *os.File, _ []byte) error {
	if err := file.Sync(); err != nil { // Only clean pages are dropped.
		return err
	}
	return unix.Fadvise(int(file.Fd()), 0, 0, unix.FADV_DONTNEED)
}

// diskBytesRead returns how many bytes a process has read from the disk, and
// not from the file cache.
func diskBytesRead(pid int) (uint64, error) {
	text, err := os.ReadFile(fmt.Sprintf("/proc/%d/io", pid))
	if err != nil {
		return 0, err
	}
	for line := range strings.Lines(string(text)) {
		var bytes uint64
		if n, _ := fmt.Sscanf(line, "read_bytes: %d", &bytes); n == 1 {
			return bytes, nil
		}
	}
	return 0, errors.New("no read_bytes in /proc/*/io")
}
