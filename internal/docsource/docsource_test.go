package docsource

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func load(t *testing.T, name string) *Source {
	t.Helper()
	s, _, err := Load(false, "github.com/isotopp/gonn/internal/docsource/testdata/"+name)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func compare[T any](t *testing.T, got []T, err error, want string) {
	t.Helper()
	var lines strings.Builder
	for _, one := range got {
		fmt.Fprintf(&lines, "%v\n", one)
	}
	if err != nil || lines.String() != want {
		t.Errorf("got %v and\n%swant\n%s", err, lines.String(), want)
	}
}

func TestMessages(t *testing.T) {
	got, err := load(t, "messages").Messages(map[string]Message{"listed": {Fields: []string{"any"}}})
	const at = "internal/docsource/testdata/messages/messages.go"
	compare(t, got, err, `{at a level [DEBUG WARN] [] [`+at+`:14]}
{in a group [ERROR] [error group scope] [`+at+`:13]}
{listed [WARN] [any] [`+at+`:15]}
{set a.setting [INFO] [name] [`+at+`:12]}
{with a logger [WARN] [first peer] [`+at+`:18]}
`)
}

func TestReplies(t *testing.T) {
	got, err := load(t, "replies").Replies("newLine", "(line).write", "(session).reply")
	const at = "internal/docsource/testdata/replies/replies.go"
	compare(t, got, err, `{200 Ready [`+at+`:28]}
{223 … … found [`+at+`:29]}
{400 Too many [`+at+`:18]}
{500 … [`+at+`:30]}
`)
}

// Whatever breaks a rule is an error with its place, and nothing else is.
func TestWhatBreaksARuleIsNamed(t *testing.T) {
	_, messages := load(t, "badmessages").Messages(map[string]Message{
		"listed twice": {Fields: []string{"any"}}, "gone": {Text: "x"},
	})
	named(t, "badmessages", messages, `the list has "listed twice" for one call, and there are 2`, `the list has "gone" for one call, and there are 0`)
	_, replies := load(t, "badreplies").Replies("(session).block", "gone")
	named(t, "badreplies", replies, "the test trusts gone, and there is no such function")
}

// named checks the errors against the comments with a want in the package, and
// against more, those without a place. A line can have further errors.
func named(t *testing.T, name string, err error, more ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: no error", name)
	}
	path := "internal/docsource/testdata/" + name + "/" + name + ".go"
	data, readErr := os.ReadFile("../../" + path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	left := strings.Split(err.Error(), "\n")
	take := func(place, want string) {
		found := false
		var rest []string
		for _, line := range left {
			if place == "" && line != want || !strings.HasPrefix(line, place) {
				rest = append(rest, line)
			} else if strings.Contains(line, want) {
				found = true
			}
		}
		if left = rest; !found {
			t.Errorf("%s%s: not reported", place, want)
		}
	}
	for i, line := range strings.Split(string(data), "\n") {
		if _, want, ok := strings.Cut(line, "// want "); ok {
			take(fmt.Sprintf("%s:%d: ", path, i+1), want)
		}
	}
	for _, want := range more {
		take("", want)
	}
	for _, line := range left {
		t.Errorf("%s: reported without a want: %s", name, line)
	}
}
