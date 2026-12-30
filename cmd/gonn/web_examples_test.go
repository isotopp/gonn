package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// The tests of the web admin app use this answer of GET /site. See
// internal/adminapi/examples_test.go.
func TestTheExampleOfTheSite(t *testing.T) {
	t.Parallel()
	example, err := os.ReadFile(filepath.Join("..", "..", "internal", "adminapi", "examples", "site.json"))
	if err != nil {
		t.Fatal(err)
	}
	answer, err := json.Marshal(webSite{
		Name: "news.example.net", Version: "v0.8.0", UptimeSeconds: 273900,
		Listeners: listenerAddresses{NNTPImplicitTLS: "[::]:563", NNTPStartTLS: "[::]:119", ManagementHTTPS: "[::]:8443"},
	})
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
		t.Errorf("the answer is not the example:\n%s", answer)
	}
}
