package readerapi_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// The examples of docs/reference/reader-api.md are the files in testdata/:
// the bodies of requests in *-request.json, and answers in the others. The
// tests here send the former and compare the latter with real answers. The
// tests of the web app in web/readers can import the same files.
//
// The page shows each file as it is. So an example is changed in both places,
// and TestThePageShowsTheExamples says where they differ.

// example returns the text of an example.
func example(t *testing.T, name string) string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// isExample checks that an answer is the one of an example, apart from white
// space and the order of fields.
func (r reply) isExample(t *testing.T, name string) {
	t.Helper()
	want := example(t, name)
	if !reflect.DeepEqual(decoded(t, r.body), decoded(t, want)) {
		t.Errorf("the answer\n%s\nis not the example %s:\n%s", r.body, name, want)
	}
}

func decoded(t *testing.T, text string) any {
	t.Helper()
	var value any
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatalf("%v in %s", err, text)
	}
	return value
}

func TestThePageShowsTheExamples(t *testing.T) {
	t.Parallel()
	page, err := os.ReadFile("../../docs/reference/reader-api.md")
	if err != nil {
		t.Fatal(err)
	}
	shown := make(map[string]int) // The line of each block.
	for _, at := range regexp.MustCompile("(?ms)^```json\n(.*?)^```$").FindAllSubmatchIndex(page, -1) {
		shown[string(page[at[2]:at[3]])] = strings.Count(string(page[:at[2]]), "\n") + 1
	}
	sources, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	var tests strings.Builder
	for _, name := range sources {
		text, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		tests.Write(text)
	}
	files, err := filepath.Glob("testdata/*.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		name := filepath.Base(path)
		text := example(t, name)
		if _, ok := shown[text]; !ok {
			t.Errorf("reader-api.md does not have %s as it is", path)
		}
		delete(shown, text)
		if !strings.Contains(tests.String(), `"`+name+`"`) {
			t.Errorf("no test uses %s", path)
		}
	}
	for _, line := range shown {
		t.Errorf("the example in line %d of reader-api.md is no file in testdata", line)
	}
}
