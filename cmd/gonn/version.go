package main

import (
	"cmp"
	"fmt"
	"io"
	"runtime"
	"runtime/debug"
	"slices"

	"github.com/spf13/cobra"
)

// version is the release, which the Makefile sets from git describe:
// go build -ldflags "-X main.version=...". Go knows it for go install; any
// other build without it is devel.
var version string

// commit is the commit of a build outside the repository, where Go records
// none: -X main.commit=... The container image is built that way.
var commit string

// releaseName is the release that gonn version and the web pages show.
func releaseName() string {
	info, _ := debug.ReadBuildInfo()
	return releaseOf(version, info)
}

// releaseOf is the given version, else the one that go install has
// downloaded, else devel. In a checkout, Go makes up a version from the last
// tag and the commit. It looks like a release that does not exist, so it does
// not count.
func releaseOf(given string, info *debug.BuildInfo) string {
	installed := ""
	if info != nil && info.Main.Version != "(devel)" && !slices.ContainsFunc(info.Settings, func(s debug.BuildSetting) bool {
		return s.Key == "vcs.revision"
	}) {
		installed = info.Main.Version
	}
	return cmp.Or(given, installed, "devel")
}

func versionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Show the gonn version, commit and Go version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			info, _ := debug.ReadBuildInfo()
			return printVersion(cmd.OutOrStdout(), releaseName(), commit, info)
		},
	}
}

// printVersion writes the release, the commit and the Go version, one per
// line. The commit comes from the build info that go build records from
// the repository, else it is givenCommit; it is "unknown" without either.
func printVersion(w io.Writer, release, givenCommit string, info *debug.BuildInfo) error {
	built, modified := givenCommit, false
	if info != nil {
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				built = setting.Value
			case "vcs.modified":
				modified = setting.Value == "true"
			}
		}
	}
	if built == "" {
		built = "unknown"
	}
	if modified {
		built += " (modified)"
	}
	_, err := fmt.Fprintf(w, "gonn %s\ncommit %s\n%s\n", release, built, runtime.Version())
	return err
}
