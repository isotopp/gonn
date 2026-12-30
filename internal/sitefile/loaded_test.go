package sitefile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckLoaded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file.yaml")
	answer := func(same bool, err error) func() (bool, error) {
		return func() (bool, error) { return same, err }
	}
	broken := errors.New("line 3 is wrong")
	if err := CheckLoaded(path, answer(false, broken)); err != nil {
		t.Errorf("without the file: %v", err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CheckLoaded(path, answer(true, nil)); err != nil {
		t.Errorf("a loaded file: %v", err)
	}
	const refusal = " has changes that are not loaded yet; run gonn reload, or undo them"
	if err := CheckLoaded(path, answer(false, nil)); err == nil || err.Error() != path+refusal {
		t.Errorf("an edited file: %v", err)
	}
	if err := CheckLoaded(path, answer(false, broken)); !errors.Is(err, broken) || !strings.HasPrefix(err.Error(), path+refusal) {
		t.Errorf("a file that cannot be read: %v", err)
	}
}
