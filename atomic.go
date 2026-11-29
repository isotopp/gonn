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
	data, err := yaml.Marshal(value)
	if err != nil {
		return err
	}
	return replaceFile(path, data)
}

func replaceFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()

	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return &fs.PathError{Op: "publish", Path: path, Err: err}
	}
	return nil
}
