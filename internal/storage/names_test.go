package storage

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// What the browser takes too (web/admin/src/logic/storage.test.ts). Rules,
// metabufs and buffers have the same names, but for the one that is reserved
// as a destination.
func TestNamesAsInTheBrowser(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile("testdata/names.json")
	if err != nil {
		t.Fatal(err)
	}
	var names struct{ Good, GoodOnlyForRules, Bad []string }
	if err := json.Unmarshal(text, &names); err != nil {
		t.Fatal(err)
	}
	buffer := BufferSettings{Name: "buffer", Size: "64KiB"}
	metabuf := MetabufSettings{Name: "metabuf", Members: []string{"buffer"}}
	rule := RuleSettings{Name: "rule", Groups: "*", Destination: "metabuf"}
	for _, name := range slices.Concat(names.Good, names.GoodOnlyForRules, names.Bad) {
		forRules := !slices.Contains(names.Bad, name)
		forAll := slices.Contains(names.Good, name)
		for _, c := range []struct {
			about string
			cfg   Configuration
			want  bool
		}{
			{"rule", Configuration{
				Buffers: []BufferSettings{buffer}, Metabufs: []MetabufSettings{metabuf},
				Rules: []RuleSettings{{Name: name, Groups: "*", Destination: "metabuf"}},
			}, forRules},
			{"metabuf", Configuration{
				Buffers: []BufferSettings{buffer}, Metabufs: []MetabufSettings{{Name: name, Members: []string{"buffer"}}},
				Rules: []RuleSettings{{Name: "rule", Groups: "*", Destination: name}},
			}, forAll},
			{"buffer", Configuration{
				Buffers: []BufferSettings{{Name: name, Size: "64KiB"}}, Metabufs: []MetabufSettings{{Name: "metabuf", Members: []string{name}}},
				Rules: []RuleSettings{rule},
			}, forAll},
		} {
			if _, err := compile(c.cfg); (err == nil) != c.want {
				t.Errorf("%q as the name of a %s: %v", name, c.about, err)
			}
		}
	}
}
