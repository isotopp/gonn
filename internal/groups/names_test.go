package groups_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/isotopp/gonn/internal/groups"
)

// What the browser takes too (web/admin/src/logic/groups.test.ts).
func TestNamesAsInTheBrowser(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile("testdata/names.json")
	if err != nil {
		t.Fatal(err)
	}
	var names struct{ Good, Bad []string }
	if err := json.Unmarshal(text, &names); err != nil {
		t.Fatal(err)
	}
	for _, name := range names.Good {
		if !groups.ValidName(name) {
			t.Errorf("%q is refused", name)
		}
	}
	for _, name := range names.Bad {
		if groups.ValidName(name) {
			t.Errorf("%q is taken", name)
		}
	}
}
