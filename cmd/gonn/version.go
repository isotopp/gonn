package main

import (
	"cmp"
	"fmt"
	"io"
	"runtime"
	"runtime/debug"

	"github.com/spf13/cobra"
)

// version is the release, which the Makefile sets from git describe:
// go build -ldflags "-X main.version=...". A build without it is devel.
var version string

// commit is the commit of a build outside the repository, where Go records
// none: -X main.commit=... The container image is built that way.
var commit string

// releaseName is version, or devel without one.
func releaseName() string { return cmp.Or(version, "devel") }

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
