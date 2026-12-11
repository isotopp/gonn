package sitefile

import (
	"io/fs"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"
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

func ReplaceFile(path string, data []byte) error {
	file, err := StageFile(path, data)
	if err != nil {
		return err
	}
	defer file.Discard()
	return file.Publish()
}

type StagedFile struct {
	path string
	temp string
}

func StageYAML(path string, value any) (StagedFile, error) {
	data, err := yaml.Marshal(value)
	if err != nil {
		return StagedFile{}, err
	}
	return StageFile(path, data)
}

func StageFile(path string, data []byte) (_ StagedFile, err error) {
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
	if err := tmp.Sync(); err != nil {
		return StagedFile{}, err
	}
	if err := tmp.Close(); err != nil {
		return StagedFile{}, err
	}
	return StagedFile{path: path, temp: tmp.Name()}, nil
}

func (f StagedFile) Discard() {
	_ = os.Remove(f.temp)
}

func (f StagedFile) Publish() error {
	if err := os.Rename(f.temp, f.path); err != nil {
		return &fs.PathError{Op: "publish", Path: f.path, Err: err}
	}
	return nil
}
