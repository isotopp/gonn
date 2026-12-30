package spamdesk

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// checkWebExample compares an answer with the example that the tests of the app use. See
// internal/adminapi/examples_test.go.
func checkWebExample(t *testing.T, name string, value any) {
	t.Helper()
	example, err := os.ReadFile(filepath.Join("..", "..", "internal", "adminapi", "examples", name))
	if err != nil {
		t.Fatal(err)
	}
	answer, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	if err := json.Unmarshal(answer, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(example, &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the answer is not the example %s:\n%s", name, answer)
	}
}
