package articletext_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/articletext"
)

// example is the expected result of one article of the collection in
// testdata/: the article is in name.eml, the example in name.json. The web
// newsreader's tests use the same files.
type example struct {
	// About says what the article shows, and the source of the result.
	About string `json:"about"`
	// Charset is the character set the caller names.
	Charset string `json:"charset"`
	// Article is the result of Decode, as any JSON.
	Article any `json:"article"`
	// Attachments holds the bytes of each attachment by its part number.
	Attachments map[int][]byte `json:"attachments"`
}

// readArticle reads an article of the collection. The files have bare line
// feeds, so that they can be read and compared with the usual tools; an
// article has CRLF.
func readArticle(t testing.TB, file string) []byte {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.ReplaceAll(raw, []byte("\n"), []byte("\r\n"))
}

func asJSON(t *testing.T, value any) string {
	t.Helper()
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestCollection(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("testdata/*.eml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no articles in testdata: %v", err)
	}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".eml")
		t.Run(name, func(t *testing.T) {
			raw := readArticle(t, file)
			source, err := os.ReadFile(strings.TrimSuffix(file, ".eml") + ".json")
			if err != nil {
				t.Fatal(err)
			}
			var want example
			decoder := json.NewDecoder(bytes.NewReader(source))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&want); err != nil {
				t.Fatal(err)
			}

			decoded := articletext.Decode(raw, want.Charset)
			got := asJSON(t, decoded)
			var gotAny any
			if err := json.Unmarshal([]byte(got), &gotAny); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(gotAny, want.Article) {
				t.Errorf("Decode gives\n%s\nwant\n%s", got, asJSON(t, want.Article))
			}

			for number, content := range want.Attachments {
				part, got, ok := articletext.Attachment(raw, want.Charset, number)
				if !ok || !bytes.Equal(got, content) || part.Number != number || part.Size != len(content) {
					t.Errorf("Attachment %d = %+v, %q, %t, want %q", number, part, got, ok, content)
				}
			}
		})
	}
}
