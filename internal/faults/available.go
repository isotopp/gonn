//go:build !netbsd

package faults

import "golang.org/x/sys/unix"

// available returns the bytes an unprivileged user may still write on the
// filesystem holding path.
func available(path string) (uint64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}
