package main

import (
	"bytes"
	"context"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
)

// gonn version uses no site: it runs with a site directory that cannot
// exist (US-06 of the operator interface).
func TestVersionNeedsNoSite(t *testing.T) {
	var stdout, stderr bytes.Buffer
	root := command()
	root.SetOut(&stdout)
	if code := run(context.Background(), root, []string{"--site", "/nonexistent/site", "version"}, &stderr); code != exitOK {
		t.Fatalf("gonn version exited %d; stderr %q", code, stderr.String())
	}
	if lines := strings.Split(strings.TrimSuffix(stdout.String(), "\n"), "\n"); len(lines) != 3 {
		t.Errorf("gonn version printed %d lines, want 3: %q", len(lines), stdout.String())
	}
}

// A build outside the repository, such as the one in the container image, is
// told its commit. What Go recorded from the repository comes first.
func TestVersionNamesTheCommit(t *testing.T) {
	recorded := &debug.BuildInfo{Settings: []debug.BuildSetting{
		{Key: "vcs.revision", Value: "1111111"}, {Key: "vcs.modified", Value: "true"},
	}}
	for _, test := range []struct {
		name, given string
		info        *debug.BuildInfo
		want        string
	}{
		{"recorded", "", recorded, "1111111 (modified)"},
		{"given", "2222222", &debug.BuildInfo{}, "2222222"},
		{"given without build info", "2222222", nil, "2222222"},
		{"recorded and given", "2222222", recorded, "1111111 (modified)"},
		{"neither", "", &debug.BuildInfo{}, "unknown"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := printVersion(&out, "v1.2.3", test.given, test.info); err != nil {
				t.Fatal(err)
			}
			if want := "gonn v1.2.3\ncommit " + test.want + "\n" + runtime.Version() + "\n"; out.String() != want {
				t.Errorf("got %q, want %q", out.String(), want)
			}
		})
	}
}
