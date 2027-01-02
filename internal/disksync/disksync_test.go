package disksync_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/isotopp/gonn/internal/disksync"
)

// The syncs succeed on an open file and fail on a closed one, with the tag
// gonnnosync and without it.
func TestSyncs(t *testing.T) {
	for name, sync := range map[string]func(*os.File) error{"File": disksync.File, "Data": disksync.Data} {
		t.Run(name, func(t *testing.T) {
			file, err := os.Create(filepath.Join(t.TempDir(), "file"))
			if err != nil {
				t.Fatal(err)
			}
			if err := sync(file); err != nil {
				t.Errorf("sync of an open file: %v", err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
			if err := sync(file); err == nil {
				t.Error("sync of a closed file succeeded")
			}
		})
	}
}

func TestFileSyncsADirectory(t *testing.T) {
	dir, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err := disksync.File(dir); err != nil {
		t.Fatal(err)
	}
}
