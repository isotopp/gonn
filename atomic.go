package main

import (
	"io/fs"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"
)

// replaceYAML publishes one complete configuration file. The generated name
// never matches a filename that a configuration reader opens.
func replaceYAML(path string, value any) error {
	file, err := stageYAML(path, value)
	if err != nil {
		return err
	}
	defer file.discard()
	return file.publish()
}

func replaceFile(path string, data []byte) error {
	file, err := stageFile(path, data)
	if err != nil {
		return err
	}
	defer file.discard()
	return file.publish()
}

type stagedFile struct {
	path string
	temp string
}

func stageYAML(path string, value any) (stagedFile, error) {
	data, err := yaml.Marshal(value)
	if err != nil {
		return stagedFile{}, err
	}
	return stageFile(path, data)
}

func stageFile(path string, data []byte) (_ stagedFile, err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return stagedFile{}, err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		return stagedFile{}, err
	}
	if err := tmp.Sync(); err != nil {
		return stagedFile{}, err
	}
	if err := tmp.Close(); err != nil {
		return stagedFile{}, err
	}
	return stagedFile{path: path, temp: tmp.Name()}, nil
}

func (f stagedFile) discard() {
	_ = os.Remove(f.temp)
}

func (f stagedFile) publish() error {
	if err := os.Rename(f.temp, f.path); err != nil {
		return &fs.PathError{Op: "publish", Path: f.path, Err: err}
	}
	return nil
}
