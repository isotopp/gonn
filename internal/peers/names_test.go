package peers_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/isotopp/gonn/internal/peers"
)

// What the browser takes too (web/admin/src/logic/peers.test.ts and web/peers/src/connection.test.ts).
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
		if !peers.ValidName(name) {
			t.Errorf("%q is refused", name)
		}
	}
	for _, name := range names.Bad {
		if peers.ValidName(name) {
			t.Errorf("%q is taken", name)
		}
	}
}
