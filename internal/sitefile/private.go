package sitefile

import (
	"errors"
	"fmt"
	"io"
	"os"

	"go.yaml.in/yaml/v3"
)

// ReadPrivateYAML decodes the YAML file at path, which has secrets, into value.
// It returns false if there is no such file. The file must be a regular one that
// neither its group nor others may access, and not a symbolic link. It must have
// one document, without keys that value does not know. what is what the file
// configures, such as "reader account", for the errors, which never quote the
// file.
func ReadPrivateYAML(path, what string, value any) (found bool, err error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return false, fmt.Errorf("%s must be a private regular file", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer file.Close()
	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)
	if err := decoder.Decode(value); err != nil {
		// YAML errors can contain the scalar value being decoded.
		return false, fmt.Errorf("%s: invalid %s configuration", path, what)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return false, fmt.Errorf("%s: expected one %s document", path, what)
	}
	return true, nil
}
