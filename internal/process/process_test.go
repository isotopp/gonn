package process

import (
	"os"
	"runtime"
	"syscall"
	"testing"
)

func known() bool { return runtime.GOOS == "linux" || runtime.GOOS == "darwin" }

// It changes the limit of the process, so nothing runs beside it.
func TestOpenFiles(t *testing.T) {
	if !known() {
		t.Skip("the system does not tell")
	}
	before := Read()
	if before.OpenFiles == nil || before.MaxFiles == nil || *before.OpenFiles < 3 || *before.MaxFiles < *before.OpenFiles {
		t.Fatalf("%v of %v files", before.OpenFiles, before.MaxFiles)
	}
	const more = 10
	for range more {
		file, err := os.Open(os.DevNull)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
	}
	if got := Read(); *got.OpenFiles != *before.OpenFiles+more {
		t.Errorf("%d files are open, and %d before %d more", *got.OpenFiles, *before.OpenFiles, more)
	}

	// Without a free one, the list of them cannot be opened.
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &limit); err != nil {
		t.Fatal(err)
	}
	none := limit
	none.Cur = 5
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &none); err != nil {
		t.Fatal(err)
	}
	full := Read()
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &limit); err != nil {
		t.Fatal(err)
	}
	if full.OpenFiles == nil || *full.OpenFiles != 5 || *full.MaxFiles != 5 {
		t.Errorf("with all in use: %v of %v files", full.OpenFiles, full.MaxFiles)
	}
}

func TestASystemThatDoesNotTell(t *testing.T) {
	t.Parallel()
	limit := uint64(9)
	if got := openFiles("", &limit); got != nil {
		t.Errorf("without a list: %d", *got)
	}
	if got := openFiles(t.TempDir()+"/missing", &limit); got != nil {
		t.Errorf("with a list that is not there: %d", *got)
	}
}
