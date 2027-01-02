package faults_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/faults"
)

// writeFaults replaces the fault file in dir with lines, through a rename,
// as the daemon tests do.
func writeFaults(t *testing.T, dir string, lines ...string) {
	t.Helper()
	staged := filepath.Join(dir, faults.FileName+".tmp")
	content := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(staged, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(staged, filepath.Join(dir, faults.FileName)); err != nil {
		t.Fatal(err)
	}
}

// closeTo reports whether two free-space readings taken moments apart
// agree, allowing for other writers on the filesystem.
func closeTo(a, b uint64) bool {
	const slack = 1 << 30
	return a+slack >= b && b+slack >= a
}

func TestFreeSpaceIsTheFilesystemsAvailableSpace(t *testing.T) {
	dir := t.TempDir()
	got, err := faults.Open(dir).FreeSpace("metadata", dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := statfsAvailable(t, dir); got == 0 || !closeTo(got, want) {
		t.Fatalf("FreeSpace = %d, statfs reports %d available", got, want)
	}
}

func TestFreeSpaceReportsAMissingPath(t *testing.T) {
	dir := t.TempDir()
	if _, err := faults.Open(dir).FreeSpace("metadata", filepath.Join(dir, "missing")); err == nil {
		t.Fatal("FreeSpace of a missing path succeeded")
	}
}
