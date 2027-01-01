package faults

import "golang.org/x/sys/unix"

// available returns the bytes an unprivileged user may still write on the
// filesystem holding path. NetBSD has no statfs, and counts the blocks of statvfs
// in units of Frsize, not Bsize.
func available(path string) (uint64, error) {
	var st unix.Statvfs_t
	if err := unix.Statvfs(path, &st); err != nil {
		return 0, err
	}
	return st.Bavail * st.Frsize, nil
}
