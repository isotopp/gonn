package main

import (
	"bytes"
	"context"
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
