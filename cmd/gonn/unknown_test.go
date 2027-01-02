package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/proposals"
)

// unknownControl answers the actions of the unknown groups as a daemon that has
// these groups does.
type unknownControl struct {
	t      *testing.T
	site   string
	mu     sync.Mutex
	groups []admission.UnknownGroup
	// settled says why a group is not to be decided on when it is looked at.
	settled map[string]string
	// refuse has errors for the next requests that change something.
	refuse []string
	sent   []string
}

func newUnknownControl(t *testing.T, list ...admission.UnknownGroup) *unknownControl {
	t.Helper()
	c := &unknownControl{t: t, site: shortControlTestDir(t), groups: list, settled: map[string]string{}}
	path := filepath.Join(c.site, "control.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	writeControlAddress(t, c.site, path)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			var req control.Request
			if json.NewDecoder(conn).Decode(&req) == nil {
				_ = json.NewEncoder(conn).Encode(c.answer(req))
			}
			_ = conn.Close()
		}
	}()
	return c
}

func (c *unknownControl) answer(req control.Request) control.Response {
	c.mu.Lock()
	defer c.mu.Unlock()
	data := func(v any) control.Response {
		raw, err := json.Marshal(v)
		if err != nil {
			return control.Response{Error: err.Error()}
		}
		return control.Response{Data: raw}
	}
	switch req.Action {
	case "group.unknown.list", "group.unknown.like":
		return data(admission.UnknownGroups{Proposals: len(c.groups), Groups: c.groups})
	case "group.unknown.show":
		if why := c.settled[req.Args[0]]; why != "" {
			return data(admission.UnknownAnswer{Settled: why})
		}
		for _, group := range c.groups {
			if group.Name == req.Args[0] {
				return data(admission.UnknownAnswer{Group: &group})
			}
		}
		return data(admission.UnknownAnswer{Settled: "never seen"})
	}
	c.sent = append(c.sent, strings.Join(append([]string{req.Action}, req.Args...), " "))
	if len(c.refuse) > 0 {
		text := c.refuse[0]
		c.refuse = c.refuse[1:]
		return control.Response{Error: text}
	}
	return control.Response{Output: "done " + req.Action + "\n"}
}

func (c *unknownControl) requests() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.sent)
}

// run runs a command under group unknown with these answers on the terminal, and
// returns the exit code, what the terminal showed, and the standard error.
func (c *unknownControl) run(answers string, args ...string) (int, string, string) {
	c.t.Helper()
	terminal := &fakeTerminal{answer: answers}
	root := command()
	var stdout, stderr bytes.Buffer
	root.SetOut(&stdout)
	code := run(withTerminal(context.Background(), terminal.open), root, append([]string{"--site", c.site, "group", "unknown"}, args...), &stderr)
	return code, terminal.asked.String(), stderr.String()
}

var (
	plainGroup    = admission.UnknownGroup{Name: "alt.plain", Proposal: true, Default: proposals.Create, Reason: "of a test", Hierarchy: "alt"}
	approvedGroup = admission.UnknownGroup{Name: "alt.approved", Proposal: true, Default: proposals.Create, Reason: "of a test", Hierarchy: "alt", MaybeModerated: true}
	oddGroup      = admission.UnknownGroup{Name: "odd.group", Proposal: true, Default: proposals.JunkHierarchy, Reason: "of a test", Hierarchy: "odd"}
	keyGroup      = admission.UnknownGroup{Name: "de.odd", Proposal: true, Default: proposals.Junk, Reason: "of a test", Hierarchy: "de.*", Key: true}
)

func shownAs(list ...admission.UnknownGroup) string { return admission.ChoiceOf(list) }

func TestUnknownReview(t *testing.T) {
	all := []admission.UnknownGroup{plainGroup, approvedGroup, oddGroup, keyGroup}
	createPlain := "group.unknown.create " + shownAs(plainGroup) + " alt.plain"
	for name, tc := range map[string]struct {
		groups  []admission.UnknownGroup
		answers string
		want    []string
		shows   string
	}{
		"Return takes the defaults": {all, "\n\ny\n\n\n", []string{
			createPlain, "group.unknown.create " + shownAs(approvedGroup) + " alt.approved moderated",
			"group.unknown.junk hierarchy odd.group", "group.unknown.junk group de.odd"}, "4 of 4: de.odd\n  default: junk, since of a test\n"},
		"the hierarchy, if it is not proposed": {all[:3], "h\ny\nl\nh\n", []string{
			"group.unknown.junk hierarchy alt.plain", "group.unknown.junk hierarchy odd.group"},
			"That is 2 of the 3 proposals, and every new group in alt that comes later.\nJunk all of alt? [y/N] "},
		"the hierarchy, no": {all[:1], "h\n\nh\nn\nl\n", nil, ""},
		"other answers": {all, "j\nc\nmaybe\nn\nl\nC\n", []string{
			"group.unknown.junk group alt.plain", "group.unknown.create " + shownAs(approvedGroup) + " alt.approved unmoderated",
			"group.unknown.create " + shownAs(keyGroup) + " de.odd"}, "h junk all of odd, l later, q quit [h]: "},
		"later changes nothing":             {all, "l\nlater\nl\nl\n", nil, ""},
		"q keeps what was decided":          {all, "\nq\n\n\n", []string{createPlain}, ""},
		"the end of the input":              {all, "\n", []string{createPlain}, ""},
		"an answer without its end is none": {all, "c", nil, ""},
		"q at the moderation":               {all[1:], "c\nq\n\n", nil, ""},
		"an unknown answer asks again":      {all[:1], "what\nc\n", []string{createPlain}, ""},
		"not offered with a key":            {all[3:], "a\nh\nj\n", []string{"group.unknown.junk group de.odd"}, "c create, j junk, l later, q quit [j]: "},
		"all like it": {all[:2], "a\ny\nl\n", []string{"group.unknown.create-like " + shownAs(all[:2]...) + " alt.plain"},
			"alt.plain\nalt.approved, moderated, since all articles are approved\nCreate these 2 groups? [y/N] "},
		"all like it, no": {all[:1], "a\n\nl\n", nil, ""},
		"no proposals":    {nil, "", nil, "no proposals\n"},
	} {
		t.Run(name, func(t *testing.T) {
			c := newUnknownControl(t, tc.groups...)
			code, asked, stderr := c.run(tc.answers, "review")
			if code != 0 || stderr != "" {
				t.Errorf("exit %d, %q", code, stderr)
			}
			if got := c.requests(); !slices.Equal(got, tc.want) {
				t.Errorf("sent\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
			if !strings.Contains(asked, tc.shows) {
				t.Errorf("the terminal showed\n%s\nwant %q in it", asked, tc.shows)
			}
		})
	}
}

// What is settled meanwhile is named and not asked about. What the daemon refuses
// comes up again.
func TestUnknownReviewLooksAgain(t *testing.T) {
	c := newUnknownControl(t, plainGroup, oddGroup)
	c.settled["alt.plain"] = "the site carries the group"
	c.refuse = []string{"it did not work"}
	code, asked, _ := c.run("j\nj\n", "review")
	if code != 0 || strings.Contains(asked, "1 of 2") || !strings.Contains(asked, "alt.plain: nothing to decide any more, the site carries the group\n") {
		t.Errorf("exit %d, the terminal showed\n%s", code, asked)
	}
	if strings.Count(asked, "2 of 2: odd.group") != 2 || !strings.Contains(asked, "gonn: it did not work\n") || len(c.requests()) != 2 {
		t.Errorf("sent %q, the terminal showed\n%s", c.requests(), asked)
	}
}

// An interrupt ends the review at once, while it waits for an answer.
func TestUnknownReviewIsInterrupted(t *testing.T) {
	c := newUnknownControl(t, plainGroup, oddGroup)
	input, typed := io.Pipe()
	defer typed.Close()
	ctx, interrupt := context.WithCancel(t.Context())
	open := func(*cobra.Command, bool) (io.ReadWriter, func(), bool) {
		return struct {
			io.Reader
			io.Writer
		}{input, io.Discard}, func() {}, true
	}
	done := make(chan int, 1)
	go func() {
		done <- run(withTerminal(ctx, open), command(), []string{"--site", c.site, "group", "unknown", "review"}, io.Discard)
	}()
	if _, err := io.WriteString(typed, "c\n"); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); len(c.requests()) == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the answer had no effect")
		}
	}
	interrupt()
	select {
	case code := <-done:
		if code != 0 || len(c.requests()) != 1 {
			t.Errorf("exit %d, sent %q", code, c.requests())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the review still waits for an answer")
	}
}

func TestUnknownReviewNeedsATerminal(t *testing.T) {
	c := newUnknownControl(t, plainGroup)
	var stderr bytes.Buffer
	code := run(withTerminal(context.Background(), noTerminal), command(), []string{"--site", c.site, "group", "unknown", "review"}, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "use gonn group unknown list, create and junk instead") {
		t.Errorf("exit %d, %q", code, stderr.String())
	}
}

func TestUnknownCreateCommand(t *testing.T) {
	like := "group.unknown.create-like " + shownAs(plainGroup, approvedGroup) + " alt.plain"
	for name, tc := range map[string]struct {
		answers string
		args    []string
		code    int
		want    []string
	}{
		"plain":                {"", []string{"alt.plain", "alt.other"}, 0, []string{"group.unknown.create  alt.plain alt.other"}},
		"asks for moderation":  {"y\n", []string{"alt.plain", "alt.approved"}, 0, []string{"group.unknown.create  alt.plain alt.approved moderated"}},
		"no answer":            {"", []string{"alt.approved"}, 1, nil},
		"--yes does not ask":   {"y\n", []string{"alt.approved", "--yes"}, 0, []string{"group.unknown.create  alt.approved"}},
		"--moderated":          {"", []string{"alt.approved", "alt.plain", "--moderated"}, 0, []string{"group.unknown.create  alt.approved moderated alt.plain moderated"}},
		"--moderated=false":    {"", []string{"alt.approved", "--moderated=false"}, 0, []string{"group.unknown.create  alt.approved unmoderated"}},
		"--like, yes":          {"y\n", []string{"--like", "alt.plain"}, 0, []string{like}},
		"--like, no":           {"n\n", []string{"--like", "alt.plain"}, 1, nil},
		"--like --yes":         {"", []string{"--like", "alt.plain", "--yes"}, 0, []string{"group.unknown.create-like  alt.plain"}},
		"--like of two":        {"", []string{"--like", "alt.plain", "alt.approved"}, 2, nil},
		"--like and moderated": {"", []string{"--like", "alt.plain", "--moderated"}, 2, nil},
	} {
		t.Run(name, func(t *testing.T) {
			c := newUnknownControl(t, plainGroup, approvedGroup)
			code, _, stderr := c.run(tc.answers, append([]string{"create"}, tc.args...)...)
			if got := c.requests(); code != tc.code || !slices.Equal(got, tc.want) {
				t.Errorf("exit %d, sent %q, %s; want %d, %q", code, got, stderr, tc.code, tc.want)
			}
		})
	}
}

func TestJunkUnknown(t *testing.T) {
	carried, err := groups.NewCatalogue([]groups.Group{{Name: "alt.carried"}, {Name: "both"}})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	s := &daemon{site: dir, admission: admission.New(admission.Options{Site: dir, Groups: carried})}
	for _, step := range []struct {
		args, want, patterns string
	}{
		{"group alt.a alt.carried alt.b", "alt.carried: the site carries the group already\nadded alt.a\nadded alt.b\n", "alt.a alt.b"},
		{"group alt.a", "nothing to add, the junk list has that already\n", "alt.a alt.b"},
		{"group alt.carried", "alt.carried: the site carries the group already\n", "alt.a alt.b"},
		{"hierarchy odd.group.x odd.other", "added odd.*\nadded odd\n", "alt.a alt.b odd.* odd"},
		{"hierarchy both.x", "added both.*\n", "alt.a alt.b odd.* odd both.*"},
		{"hierarchy single", "added single.*\nadded single\n", "alt.a alt.b odd.* odd both.* single.* single"},
		{"group good.x bad..x", "", "alt.a alt.b odd.* odd both.* single.* single"},
		{"group good.x alt.*", "", "alt.a alt.b odd.* odd both.* single.* single"},
		{"group junk", "", "alt.a alt.b odd.* odd both.* single.* single"},
	} {
		got, err := s.junkUnknown(strings.Fields(step.args))
		if got != step.want || (err != nil) != (step.want == "") {
			t.Errorf("%s: printed %q, %v; want %q", step.args, got, err, step.want)
		}
		if got := strings.Join(s.junkList.Patterns(), " "); got != step.patterns {
			t.Errorf("%s: the list is %q; want %q", step.args, got, step.patterns)
		}
	}
	if _, err := s.addJunk([]string{"!fine.x"}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.junkUnknown([]string{"hierarchy", "fine.x"}); err == nil || !strings.Contains(err.Error(), "exception") {
		t.Errorf("over an exception: %q, %v", got, err)
	}
}
