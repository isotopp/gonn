package apirecord_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/apirecord"
)

const recorded = `# A comment.

PUT /cups/{id}
  request: object, required
  request.name: string, required
  request.size: integer, may be missing
  answer: 200, object
  answer.id: integer

errors
  code not_found: 404
  text "http: too large": 413
`

func parse(t *testing.T, text string) apirecord.Record {
	t.Helper()
	record, err := apirecord.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func TestCompare(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		old, new string // The change of the code.
		// broken and added are the entries that are named, or empty.
		broken, added string
	}{
		{name: "nothing"},
		{"a removed call", recorded[strings.Index(recorded, "PUT"):strings.Index(recorded, "errors")], "", "PUT /cups/{id}", ""},
		{"a removed field", "  answer.id: integer\n", "", "answer.id", ""},
		{"a renamed field", "answer.id", "answer.number", "answer.id", "answer.number"},
		{"another type", "answer.id: integer", "answer.id: string", "answer.id", ""},
		{"a field that may be missing now", "answer.id: integer", "answer.id: integer, may be missing", "answer.id", ""},
		{"a field that is required now", "integer, may be missing", "integer, required", "request.size", ""},
		{"a new required field", "  answer:", "  request.colour: string, required\n  answer:", "request.colour", ""},
		{"another status of an answer", "200, object", "201, object", "answer", ""},
		{"another status of an error", "not_found: 404", "not_found: 410", "code not_found", ""},
		{"another text of an error", "too large", "too much", `text "http: too large"`, `text "http: too much"`},
		{"a new call", "errors\n", "POST /cups\n  request: object, required\n  request.name: string, required\nerrors\n", "", "POST /cups"},
		{"a new optional field", "  answer:", "  request.colour: string, may be missing\n  answer:", "", "request.colour"},
		{"a new optional object that needs a field", "  answer:",
			"  request.lid: object, may be missing\n  request.lid.size: integer, required\n  answer:", "", "request.lid.size"},
		{"a new field of an answer", "  answer.id", "  answer.full: true or false\n  answer.id", "", "answer.full"},
		{"a new error", "errors\n", "errors\n  code full: 409\n", "", "code full"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			code := strings.Replace(recorded, c.old, c.new, 1)
			if c.name != "nothing" && code == recorded {
				t.Fatal("the test changes nothing")
			}
			problems := strings.Join(apirecord.Compare("cups-v1.txt", parse(t, recorded), parse(t, code)), "\n")
			for _, want := range []struct{ entry, words string }{{c.broken, "breaks the version: "}, {c.added, "not recorded: "}} {
				found := ""
				for problem := range strings.SplitSeq(problems, "\n") {
					if strings.Contains(problem, want.words) {
						found += problem + "\n"
					}
				}
				if want.entry == "" && found != "" || !strings.Contains(found, want.entry) {
					t.Errorf("%q should be named as %q:\n%s", want.entry, want.words, problems)
				}
			}
			if c.broken != "" && (!strings.Contains(problems, "ADR 0001") || !strings.Contains(problems, "operator")) {
				t.Errorf("no word of the rule:\n%s", problems)
			}
			if c.added != "" && !strings.Contains(problems, "cups-v1.txt") {
				t.Errorf("no word of where to record it:\n%s", problems)
			}
			if again := apirecord.Compare("cups-v1.txt", parse(t, code), parse(t, code)); len(again) > 0 {
				t.Errorf("recorded, it still fails: %s", again)
			}
		})
	}
}

func TestParseRefusesWhatItCannotRead(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"an entry without a section": "  answer: 200\n",
		"an entry without a value":   "GET /\n  answer\n",
		"an entry twice":             "GET /\n  answer: 200\n  answer: 200\n",
		"a section twice":            "GET /\nGET /\n",
	} {
		if _, err := apirecord.Parse(text); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

type pair struct{ first, last int }

func (*pair) UnmarshalJSON([]byte) error { return nil }

type common struct {
	Name string `json:"name"`
}

type cup struct {
	common
	Size    int             `json:"size,omitempty"`
	Made    *time.Time      `json:"made"`
	Saucer  *common         `json:"saucer,omitempty"`
	Extra   json.RawMessage `json:"extra"`
	Colours map[string]bool `json:"colours"`
	Stack   []cup           `json:"stack,omitempty"`
	Marks   [][2]int        `json:"marks"`
	Secret  string          `json:"-"`
	private pair
}

func TestFieldsAreThoseOfTheJSON(t *testing.T) {
	t.Parallel()
	fields, err := apirecord.Fields(reflect.TypeFor[cup](), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []apirecord.Field{
		{Type: "object"},
		{Path: ".name", Type: "string"},
		{Path: ".size", Type: "integer", Omitted: true},
		{Path: ".made", Type: "time or null"},
		{Path: ".saucer", Type: "object", Omitted: true},
		{Path: ".saucer.name", Type: "string"},
		{Path: ".extra", Type: "any JSON"},
		{Path: ".colours", Type: "object with any names"},
		{Path: ".colours{}", Type: "true or false"},
		{Path: ".stack", Type: "array", Omitted: true},
		{Path: ".stack[]", Type: "object as the whole"},
		{Path: ".marks", Type: "array"},
		{Path: ".marks[]", Type: "array of 2"},
		{Path: ".marks[][]", Type: "integer"},
	}
	if !reflect.DeepEqual(fields, want) {
		t.Errorf("fields\n%+v\nwant\n%+v", fields, want)
	}

	// What the fields cannot be known of is an error, and not left out.
	for _, unknown := range []reflect.Type{reflect.TypeFor[any](), reflect.TypeFor[pair](), reflect.TypeFor[[]byte](), reflect.TypeFor[struct {
		Number int `json:"number,string"`
	}]()} {
		if fields, err := apirecord.Fields(unknown, nil); err == nil {
			t.Errorf("%v has the fields %+v", unknown, fields)
		}
	}
	special := map[reflect.Type]string{reflect.TypeFor[pair](): "a pair"}
	if fields, err := apirecord.Fields(reflect.TypeFor[pair](), special); err != nil || len(fields) != 1 || fields[0].Type != "a pair" {
		t.Errorf("a type with a name: %+v, %v", fields, err)
	}
}
