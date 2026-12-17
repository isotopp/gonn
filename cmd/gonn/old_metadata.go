package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gonn/internal/metadata"
	"gonn/internal/outbound"
	"gonn/internal/site"
	"gonn/internal/sitefile"
)

// explainOldMetadata adds to the error for a metadata.sqlite of an older gonn
// what the operator can do: the files to delete, one on a line. Any other
// error stays as it is.
//
// The queues go with the database because their entries name articles that only
// it could find. They would do no harm: delivery drops such entries. The
// buffers stay, because gonn does not make new ones by itself.
func explainOldMetadata(err error, siteDir string, cfg site.Config) error {
	var old *metadata.OldSchemaError
	if !errors.As(err, &old) {
		return err
	}
	databases := []string{old.Path}
	peers := sitefile.Path(siteDir, cfg.Paths.Peers)
	// Without the list of peers the message still names the database.
	entries, _ := os.ReadDir(peers)
	for _, peer := range entries {
		databases = append(databases, filepath.Join(peers, peer.Name(), outbound.QueueFile))
	}
	var files strings.Builder
	for _, database := range databases {
		for _, suffix := range []string{"", "-wal", "-shm"} { // As SQLite names them.
			if info, err := os.Lstat(database + suffix); err == nil && info.Mode().IsRegular() {
				fmt.Fprintf(&files, "  %s\n", database+suffix)
			}
		}
	}
	return fmt.Errorf(`%w
The history, articles and article numbers in it cannot be used. gonn did not start, and nothing was changed.
To start with an empty history, delete these files and start gonn again:
%sLeave the buffers (*.cycbuff). New articles overwrite the old ones, which can no longer be read.
Article numbers begin at 1 again. Posts waiting for peers and control messages waiting for review are lost.`, err, files.String())
}
