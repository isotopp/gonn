package sitefile

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// ErrNotLoaded says that a file was not saved, since somebody changed it by hand
// and gonn did not load that yet.
var ErrNotLoaded = errors.New("has changes that are not loaded yet; run gonn reload, or undo them")

// CheckLoaded returns ErrNotLoaded if somebody changed the file at path since gonn
// last read or wrote it. Whoever saves a file from memory calls it first, since
// the save would undo that change without a word.
//
// loaded reads the file and reports whether it says the same as gonn has in
// memory. It compares what the save would lose: not the comments in a file that
// UpdateYAML saves, which keeps them. If it fails, the file is one that gonn
// never loaded, and that is refused too.
//
// Without the file there is nothing to lose: the first save makes it, and a
// save after somebody deleted it makes it again.
func CheckLoaded(path string, loaded func() (bool, error)) error {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	same, err := loaded()
	if err == nil && same {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s %w: %w", path, ErrNotLoaded, err)
	}
	return fmt.Errorf("%s %w", path, ErrNotLoaded)
}

// SameYAML reports whether a and b are saved as the same YAML.
func SameYAML(a, b any) (bool, error) {
	first, err := MarshalYAML(a)
	if err != nil {
		return false, err
	}
	second, err := MarshalYAML(b)
	return bytes.Equal(first, second), err
}
