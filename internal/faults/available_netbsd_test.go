package faults_test

import (
	"testing"

	"golang.org/x/sys/unix"
)

// statfsAvailable is what an unprivileged user may still write on the
// filesystem holding path.
func statfsAvailable(t *testing.T, path string) uint64 {
	t.Helper()
	var st unix.Statvfs_t
	if err := unix.Statvfs(path, &st); err != nil {
		t.Fatal(err)
	}
	return st.Bavail * st.Frsize
}
