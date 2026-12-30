// Package process says what this process takes of the system, for its metrics.
package process

import (
	"errors"
	"os"
	"runtime"
	"syscall"
)

// Stats is one reading. A number that the system does not tell is nil.
type Stats struct {
	// OpenFiles is how many files, sockets included, are open, and MaxFiles how many may
	// be.
	OpenFiles, MaxFiles *uint64
}

// Read asks the system.
func Read() Stats {
	limit := maxFiles()
	return Stats{OpenFiles: openFiles(descriptors(), limit), MaxFiles: limit}
}

func maxFiles() *uint64 {
	var limit syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_NOFILE, &limit) != nil {
		return nil
	}
	files := uint64(limit.Cur)
	return &files
}

// descriptors is the directory that has a name for each open file, or empty.
func descriptors() string {
	switch runtime.GOOS {
	case "linux":
		return "/proc/self/fd"
	case "darwin":
		return "/dev/fd"
	}
	return ""
}

// openFiles counts the names in dir. limit is what maxFiles returned.
func openFiles(dir string, limit *uint64) *uint64 {
	if dir == "" {
		return nil
	}
	list, err := os.Open(dir)
	if errors.Is(err, syscall.EMFILE) {
		return limit // All are in use, so not even the list can be opened.
	}
	if err != nil {
		return nil
	}
	defer list.Close()
	names, err := list.Readdirnames(-1)
	if err != nil || len(names) == 0 {
		return nil
	}
	files := uint64(len(names) - 1) // Without the list.
	return &files
}
