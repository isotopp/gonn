package site

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/isotopp/gonn/internal/sitefile"
)

// SecretFileError is what is wrong with the file that a setting with Secret names. Its
// text has the setting, and neither the value nor the path, since somebody may have put
// the secret itself there. So it can be shown to everybody who may see the settings.
type SecretFileError struct {
	Setting string
	// Err has no path. It is the error of the system, or says what the file must be.
	Err error
}

func (e *SecretFileError) Error() string {
	switch {
	case errors.Is(e.Err, fs.ErrNotExist):
		return fmt.Sprintf("the file of %s is not there", e.Setting)
	case errors.Is(e.Err, sitefile.ErrNotPrivate):
		return fmt.Sprintf("the file of %s %v", e.Setting, e.Err)
	}
	return fmt.Sprintf("the file of %s cannot be used: %v", e.Setting, e.Err)
}

func (e *SecretFileError) Unwrap() error { return e.Err }

// secretFileError makes a SecretFileError of an error about the file of setting, or nil
// of nil.
func secretFileError(setting string, err error) error {
	if err == nil {
		return nil
	}
	if file, found := errors.AsType[*fs.PathError](err); found {
		err = file.Err
	} else if errors.Is(err, sitefile.ErrNotPrivate) {
		err = sitefile.ErrNotPrivate
	}
	return &SecretFileError{Setting: setting, Err: err}
}
