package main

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"
)

// group add and group moderate send --submission after the description
// and the moderation state. group add --description and group describe send the description as
// one argument, an empty one to clear it. A description or a group apply
// batch that is not UTF-8 is refused before anything is sent: the control
// request is JSON, which would replace its bytes (US-07).
func TestGroupDescriptionRequests(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		args    []string
		stdin   string
		want    int
		actions []string
	}{
		{"add without a description", []string{"group", "add", "local.a"}, "", 0,
			[]string{"group.add local.a false"}},
		{"add with a description", []string{"group", "add", "local.a", "--moderated", "--description", "Two words"}, "", 0,
			[]string{"group.add local.a true Two words"}},
		{"add with a form", []string{"group", "add", "local.a", "--moderated", "--submission", "plain"}, "", 0,
			[]string{"group.add local.a true  plain"}},
		{"add with a description and a form", []string{"group", "add", "local.a", "--moderated", "--description", "Text", "--submission", "wrapped"}, "", 0,
			[]string{"group.add local.a true Text wrapped"}},
		{"moderate", []string{"group", "moderate", "local.a", "true"}, "", 0,
			[]string{"group.moderate local.a true"}},
		{"moderate with a form", []string{"group", "moderate", "local.a", "true", "--submission", "plain"}, "", 0,
			[]string{"group.moderate local.a true plain"}},
		{"describe", []string{"group", "describe", "local.a", "New text"}, "", 0,
			[]string{"group.describe local.a New text"}},
		{"describe with an empty text", []string{"group", "describe", "local.a", ""}, "", 0,
			[]string{"group.describe local.a "}},
		{"describe without a text", []string{"group", "describe", "local.a"}, "", 2, nil},
		{"add with a description not UTF-8", []string{"group", "add", "local.a", "--description", "\xdcber"}, "", 1, nil},
		{"describe not UTF-8", []string{"group", "describe", "local.a", "\xdcber"}, "", 1, nil},
		{"apply not UTF-8", []string{"group", "apply"}, "add local.a \xdcber\n", 1, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			site := shortControlTestDir(t)
			actions := recordingControl(t, site)
			root := command()
			var stdout, stderr bytes.Buffer
			root.SetOut(&stdout)
			root.SetIn(strings.NewReader(tc.stdin))
			got := run(withTerminal(context.Background(), noTerminal), root, append([]string{"--site", site}, tc.args...), &stderr)
			if got != tc.want {
				t.Errorf("gonn %q exited %d, want %d; stderr %q", tc.args, got, tc.want, stderr.String())
			}
			if tc.want == 1 && !strings.Contains(stderr.String(), "UTF-8") {
				t.Errorf("stderr = %q, want it to name UTF-8", stderr.String())
			}
			if a := actions(); !slices.Equal(a, tc.actions) {
				t.Errorf("sent %q, want %q", a, tc.actions)
			}
		})
	}
}
