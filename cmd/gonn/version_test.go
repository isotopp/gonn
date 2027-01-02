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

// go install downloads a version and has no repository. The version that Go
// makes up in a checkout is none of ours, and the Makefile's comes first.
func TestTheReleaseComesFromTheMakefileOrGoInstall(t *testing.T) {
	downloaded := &debug.BuildInfo{Main: debug.Module{Version: "v0.13.0"}}
	checkout := &debug.BuildInfo{
		Main:     debug.Module{Version: "v0.13.1-0.20270102120000-111111111111"},
		Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "1111111"}},
	}
	for _, test := range []struct {
		name, given string
		info        *debug.BuildInfo
		want        string
	}{
		{"go install", "", downloaded, "v0.13.0"},
		{"go build in a checkout", "", checkout, "devel"},
		{"go build without a repository", "", &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, "devel"},
		{"no build info", "", nil, "devel"},
		{"make build", "v0.13.0-2-g1111111", checkout, "v0.13.0-2-g1111111"},
		{"given and downloaded", "v0.14.0", downloaded, "v0.14.0"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := releaseOf(test.given, test.info); got != test.want {
				t.Errorf("got %q, want %q", got, test.want)
			}
		})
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
