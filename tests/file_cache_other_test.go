//go:build !darwin && !linux

package tests

import "errors"

// dropFileCache and diskBytesRead are for macOS and Linux; see
// file_cache_test.go.
func dropFileCache(path string) (size, after int64, err error) {
	return 0, 0, errors.ErrUnsupported
}

func diskBytesRead(pid int) (uint64, error) { return 0, errors.ErrUnsupported }
