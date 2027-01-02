package password_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/isotopp/gonn/internal/password"
)

// What the browser takes too (web/admin/src/logic/readers.test.ts).
func TestUsernamesAsInTheBrowser(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile("testdata/usernames.json")
	if err != nil {
		t.Fatal(err)
	}
	var names struct{ Good, GoodButNotInTheBrowser, Bad []string }
	if err := json.Unmarshal(text, &names); err != nil {
		t.Fatal(err)
	}
	for _, name := range append(names.Good, names.GoodButNotInTheBrowser...) {
		if !password.ValidUsername(name) {
			t.Errorf("%q is refused", name)
		}
	}
	for _, name := range names.Bad {
		if password.ValidUsername(name) {
			t.Errorf("%q is taken", name)
		}
	}
}
