//go:build !darwin && !linux

package headerfile

import "errors"

func dropFileCache(string) error { return errors.ErrUnsupported }
