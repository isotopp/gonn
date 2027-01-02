package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/isotopp/gonn/internal/metadata"
)

// explainOldMetadata adds to the error for a metadata.sqlite of an older gonn
// what the operator can do: the files to delete, one on a line. Any other
// error stays as it is. The buffers stay, because gonn does not make new ones by
// itself.
func explainOldMetadata(err error) error {
	var old *metadata.OldSchemaError
	if !errors.As(err, &old) {
		return err
	}
	var files strings.Builder
	for _, suffix := range []string{"", "-wal", "-shm"} { // As SQLite names them.
		if info, err := os.Lstat(old.Path + suffix); err == nil && info.Mode().IsRegular() {
			fmt.Fprintf(&files, "  %s\n", old.Path+suffix)
		}
	}
	return fmt.Errorf(`%w
The history, articles and article numbers in it cannot be used. gonn did not start, and nothing was changed.
To start with an empty history, delete these files and start gonn again:
%sLeave the buffers (*.cycbuff). New articles overwrite the old ones, which can no longer be read.
Article numbers begin at 1 again. Posts waiting for peers and control messages waiting for review are lost.`, err, files.String())
}
