package sitefile

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"

	"github.com/isotopp/gonn/internal/disksync"
)

// ReplaceYAML publishes one complete configuration file. The generated name
// never matches a filename that a configuration reader opens.
func ReplaceYAML(path string, value any) error {
	file, err := StageYAML(path, value)
	if err != nil {
		return err
	}
	defer file.Discard()
	return file.Publish()
}

// ReplaceFile publishes data as the complete contents of path, through a
// temporary file in the same directory.
func ReplaceFile(path string, data []byte) error {
	file, err := stageFile(path, data)
	if err != nil {
		return err
	}
	defer file.Discard()
	return file.Publish()
}

// CreateFile publishes data as the complete contents of path, which must
// not exist yet, through a temporary file in the same directory that is
// linked into place. If path exists, it is left as it is and the error
// matches fs.ErrExist.
func CreateFile(path string, data []byte) error {
	file, err := stageFile(path, data)
	if err != nil {
		return err
	}
	defer file.Discard()
	if err := os.Link(file.temp, path); err != nil {
		var link *os.LinkError
		if errors.As(err, &link) {
			err = link.Err
		}
		return &fs.PathError{Op: "create", Path: path, Err: err}
	}
	return SyncDirectory(filepath.Dir(path))
}

// RemoveFile removes path and syncs its directory, so the file does not
// come back after a power loss. A missing file is not an error.
func RemoveFile(path string) error {
	if err := os.Remove(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return SyncDirectory(filepath.Dir(path))
}

// ErrNotSynced is in the error of a save that has put the new file in place and
// then could not sync the directory. Whoever reads the file from now on gets the
// new one, also after gonn was killed. After a power failure it may be the old one.
// Who acts on a failed save, by undoing what the file names, looks for it first.
var ErrNotSynced = errors.New("saved, but a power failure may undo it")

// StagedFile is a complete file written and synced under a temporary name
// next to its destination. Publish renames it into place; Discard removes it.
type StagedFile struct {
	path string
	temp string
}

// StageYAML stages value, marshalled as YAML, for path.
func StageYAML(path string, value any) (StagedFile, error) {
	data, err := MarshalYAML(value)
	if err != nil {
		return StagedFile{}, err
	}
	return stageFile(path, data)
}

// MarshalYAML encodes value as every YAML file gonn writes is laid out:
// two spaces per level, with list dashes indented one level under their
// key.
func MarshalYAML(value any) ([]byte, error) {
	var out bytes.Buffer
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	if err := encoder.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// stageFile stages data for path.
func stageFile(path string, data []byte) (_ StagedFile, err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return StagedFile{}, err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		return StagedFile{}, err
	}
	if err := disksync.File(tmp); err != nil {
		return StagedFile{}, err
	}
	if err := tmp.Close(); err != nil {
		return StagedFile{}, err
	}
	return StagedFile{path: path, temp: tmp.Name()}, nil
}

// Discard removes the temporary file. After Publish it does nothing.
func (f StagedFile) Discard() {
	_ = os.Remove(f.temp)
}

// Publish renames the temporary file over the destination and syncs the
// directory, so the new file, and not the old one, is there after a power
// loss. If only the directory sync fails, the error matches ErrNotSynced.
func (f StagedFile) Publish() error {
	if err := os.Rename(f.temp, f.path); err != nil {
		return &fs.PathError{Op: "publish", Path: f.path, Err: err}
	}
	if err := SyncDirectory(filepath.Dir(f.path)); err != nil {
		return fmt.Errorf("%w: %w", ErrNotSynced, err)
	}
	return nil
}

// SyncDirectory syncs the directory dir, so that the files made in it are
// there after a power loss. Its error names the directory.
func SyncDirectory(dir string) error {
	if err := syncDirectory(dir); err != nil {
		return &fs.PathError{Op: "sync directory", Path: dir, Err: err}
	}
	return nil
}

// syncDirectory does the work of SyncDirectory. Package tests replace it to see
// when the directory is synced.
var syncDirectory = func(dir string) error {
	file, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(disksync.File(file), file.Close())
}
