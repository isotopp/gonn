package control_test

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/control"
)

func TestChanged(t *testing.T) {
	t.Parallel()
	list := func(text string) []control.Value { return []control.Value{{Name: "groups", Text: text, List: true}} }
	long := "comp.lang.c,comp.lang.ada,comp.lang.awk,comp.lang.basic,comp.lang.eiffel,comp.lang.forth,comp.lang.fortran,comp.lang.lisp"
	for _, c := range []struct {
		name          string
		before, after []control.Value
		old, new      string
	}{
		{"one value", []control.Value{{Text: "400"}}, []control.Value{{Text: "2 GiB"}}, "400", "2 GiB"},
		{"no value", []control.Value{{}}, []control.Value{{Text: "a b"}}, `""`, "a b"},
		{"nothing", []control.Value{{Name: "a", Text: "1"}}, []control.Value{{Name: "a", Text: "1"}}, "", ""},
		{"only what differs", []control.Value{{Name: "a", Text: "1"}, {Name: "b", Text: "x y"}, {Name: "gone", Text: "z"}},
			[]control.Value{{Name: "a", Text: "1"}, {Name: "b"}, {Name: "here", Text: "w"}}, `b="x y" gone=z`, `b="" here=w`},
		{"a removed thing", []control.Value{{Name: "a", Text: "1"}, {Name: "password", Text: "hidden", Secret: true}}, nil, "a=1", ""},
		{"a password", []control.Value{{Name: "password", Text: "hidden-1", Secret: true}}, []control.Value{{Name: "password", Text: "hidden-2", Secret: true}}, "", "password=changed"},
		{"a short list", list("comp.*"), list("comp.*,!comp.x"), "groups=comp.*", "groups=comp.*,!comp.x"},
		{"a long list", list(long), list(strings.Replace(long, "comp.lang.awk", "rec.food,rec.arts", 1)), `groups="removed comp.lang.awk"`, `groups="added rec.food,rec.arts"`},
		{"a longer list", list(long), list(long + ",rec.food"), `groups="nothing removed"`, `groups="added rec.food"`},
		// The order counts in a list of patterns.
		{"another order", list("rec.food," + long), list(long + ",rec.food"), `groups="another order"`, `groups="the same in this order: ` + long + `,rec.food"`},
	} {
		if old, new := control.Changed(c.before, c.after); old != c.old || new != c.new {
			t.Errorf("%s: old %q, new %q; want %q and %q", c.name, old, new, c.old, c.new)
		}
	}
	old, new := control.Changed(list(strings.Repeat("ü,", 1000)), []control.Value{{Name: "a", Text: strings.Repeat("ü ", 1000)}})
	for _, text := range []string{old, new} {
		if len(text) > control.MaxValues || !utf8.ValidString(text) {
			t.Errorf("%d bytes: %q", len(text), text)
		}
	}
}

// Only the action that the entry describes says what changed, also if another carries it.
func TestNoteChange(t *testing.T) {
	t.Parallel()
	before, after := []control.Value{{Text: "report"}}, []control.Value{{Text: "drop"}}
	set := control.Request{Action: "config.set", Args: []string{"spam.body", "drop"}}
	for _, c := range []struct {
		req    control.Request
		before []control.Value
		want   string
	}{
		{set, before, "report drop"},
		{control.Request{Action: "spam.drop", Args: append([]string{"any", set.Action}, set.Args...)}, before, "report drop"},
		{control.Request{Action: "group.junk.enable"}, before, " "},
		{set, nil, " "},
	} {
		ctx := control.CollectChange(t.Context(), c.req)
		control.NoteChange(ctx, "config.set", c.before, after)
		old, new := control.NotedChange(ctx)
		if got := fmt.Sprintf("%s %s", old, new); got != c.want {
			t.Errorf("%v: %q; want %q", c.req, got, c.want)
		}
	}
	control.NoteChange(t.Context(), "config.set", before, after)
	if old, new := control.NotedChange(t.Context()); old+new != "" {
		t.Errorf("without a place: %q, %q", old, new)
	}
}
