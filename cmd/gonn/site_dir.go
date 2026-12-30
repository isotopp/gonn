package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
)

// siteEnv names the variable that sets the site directory when --site is
// not given.
const siteEnv = "GONN_SITE"

// The sources of the site directory, as errors name them.
const (
	siteFromFlag    = "--site"
	siteFromEnv     = siteEnv
	siteFromDefault = "default"
)

// resolveSite sets dir from --site, else GONN_SITE, else the current
// directory, and returns where it came from. An empty GONN_SITE counts as
// unset, as it does in the checkgroups script.
func resolveSite(dir *string, flagGiven bool) string {
	source := siteFromFlag
	if !flagGiven {
		*dir, source = os.Getenv(siteEnv), siteFromEnv
		if *dir == "" {
			source = siteFromDefault
		}
	}
	if *dir == "" {
		*dir = "."
	}
	return source
}

type siteSourceKey struct{}

func withSiteSource(ctx context.Context, source string) context.Context {
	return context.WithValue(ctx, siteSourceKey{}, source)
}

// describeSite names a site directory and where it came from, for errors
// that cannot reach the running site: "/var/lib/gonn (from GONN_SITE)".
func describeSite(ctx context.Context, dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	switch source, _ := ctx.Value(siteSourceKey{}).(string); source {
	case siteFromFlag, siteFromEnv:
		return fmt.Sprintf("%s (from %s)", dir, source)
	default:
		return dir + " (the default)"
	}
}

// warnSiteDirectory warns if more users than its owner can write to the site
// directory. They could replace any file in it, whatever the mode of that file.
func warnSiteDirectory(dir string) {
	info, err := os.Stat(dir)
	if err != nil {
		return // Reading site.yaml says more about that.
	}
	if mode := info.Mode().Perm(); mode&0o022 != 0 {
		slog.Warn("others can write to the site directory", "directory", dir, "mode", fmt.Sprintf("%04o", mode))
	}
}
