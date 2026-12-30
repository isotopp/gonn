// Package sitefile holds the helpers every layer uses for files in a site
// directory: resolving names against the site, replacing files atomically,
// and parsing and formatting the sizes and times those files contain.
package sitefile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Path resolves name against the site directory. An absolute name is
// returned unchanged.
func Path(site, name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	return filepath.Join(site, name)
}

// ErrNotPrivate says what a file with a secret must be, as the end of a sentence.
var ErrNotPrivate = errors.New("must be a private regular file")

// CheckPrivate refuses a file holding a secret unless it is a regular file
// that neither its group nor others may access, the rule peer files follow.
// A symbolic link is judged by the file it names.
func CheckPrivate(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%s %w", path, ErrNotPrivate)
	}
	return nil
}
