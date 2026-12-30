package main

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

// The access is in the request, so that the journal has it, and full if nobody
// says otherwise.
func TestAdminCommandsSendTheAccess(t *testing.T) {
	site := shortControlTestDir(t)
	actions := recordingControl(t, site)
	for _, args := range [][]string{
		{"add", "kris", "--password-file", "-"},
		{"add", "zoe", "--read-only", "--password-file", "-"},
		{"access", "zoe", "full"},
		{"rotate", "zoe", "--password-file", "-"},
	} {
		root := command()
		root.SetOut(new(bytes.Buffer))
		root.SetIn(strings.NewReader("sample-secret\n"))
		var stderr bytes.Buffer
		if code := run(t.Context(), root, append([]string{"--site", site, "admin"}, args...), &stderr); code != 0 {
			t.Errorf("gonn admin %v: exit %d, %s", args, code, &stderr)
		}
	}
	want := []string{"admin.add kris full sample-secret", "admin.add zoe read-only sample-secret", "admin.access zoe full", "admin.rotate zoe sample-secret"}
	if got := actions(); !slices.Equal(got, want) {
		t.Errorf("sent %q; want %q", got, want)
	}
}
