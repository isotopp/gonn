// Package process says what this process takes of the system, for its metrics.
package process

import (
	"errors"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Stats is one reading. A number that the system does not tell is nil.
type Stats struct {
	// OpenFiles is how many files, sockets included, are open, and MaxFiles how many may
	// be.
	OpenFiles, MaxFiles *uint64
	// Memory is the resident memory in bytes, and CPU the time on the processors, of the
	// program and of the system for it.
	Memory *uint64
	CPU    *time.Duration
	// Goroutines is known everywhere.
	Goroutines int
}

// Read asks the system.
func Read() Stats {
	limit := maxFiles()
	return Stats{OpenFiles: openFiles(descriptors(), limit), MaxFiles: limit, Memory: memory(statm), CPU: cpuTime(), Goroutines: runtime.NumGoroutine()}
}

func maxFiles() *uint64 {
	var limit syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_NOFILE, &limit) != nil {
		return nil
	}
	files := uint64(limit.Cur)
	return &files
}

// statm is the file in which Linux has the memory of the process. Elsewhere there is none.
const statm = "/proc/self/statm"

// memory reads the second number of a file like statm, which counts pages.
func memory(file string) *uint64 {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	fields := strings.Fields(string(data))
	if len(fields) < 2 {
		return nil
	}
	pages, err := strconv.ParseUint(fields[1], 10, 64)
	if err != nil {
		return nil
	}
	size := pages * uint64(os.Getpagesize())
	return &size
}

func cpuTime() *time.Duration {
	var usage syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &usage) != nil {
		return nil
	}
	used := time.Duration(usage.Utime.Nano() + usage.Stime.Nano())
	return &used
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
