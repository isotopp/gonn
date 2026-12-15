package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"gonn/internal/control"
	"gonn/internal/sitefile"
)

// movedPaths is the old → new command mapping of US-06, written out here
// as the independent source the command tree is checked against.
var movedPaths = map[string]string{
	"gonn operator group":      "gonn group",
	"gonn operator controlmsg": "gonn group control",
	"gonn operator expire":     "gonn storage expire",
	"gonn operator config":     "gonn config",
	"gonn user":                "gonn reader",
}

// Every runnable command under an old path sends the control request its
// new path sends, and says once on standard error where it moved and that
// it goes in the next release. The new path says nothing on standard error.
func TestOldPathsRunTheirNewPathAndWarn(t *testing.T) {
	site := shortControlTestDir(t)
	requests := fakeControlSocket(t, site)

	covered := map[string]bool{}
	for _, old := range runnablePaths(command(), true) {
		newPath, prefix := movedPath(old.CommandPath())
		if newPath == "" {
			t.Errorf("%s is hidden but is not a moved path", old.CommandPath())
			continue
		}
		covered[prefix] = true
		t.Run(old.CommandPath(), func(t *testing.T) {
			args := sampleArgs(old)
			oldRequest, oldStderr := runSample(t, site, requests, append(strings.Fields(old.CommandPath())[1:], args...))
			newRequest, newStderr := runSample(t, site, requests, append(strings.Fields(newPath)[1:], args...))
			if !bytes.Equal(oldRequest, newRequest) {
				t.Errorf("%s sent %s, %s sent %s", old.CommandPath(), oldRequest, newPath, newRequest)
			}
			if newStderr != "" {
				t.Errorf("%s wrote %q to stderr", newPath, newStderr)
			}
			want := "gonn: " + old.CommandPath() + " is deprecated and goes in the next release; use " + newPath + "\n"
			if oldStderr != want {
				t.Errorf("%s stderr = %q, want %q", old.CommandPath(), oldStderr, want)
			}
		})
	}
	for prefix := range movedPaths {
		if !covered[prefix] {
			t.Errorf("no runnable command under %s", prefix)
		}
	}
}

// --help lists only the new paths: neither operator nor user, and no
// visible command sits under a moved prefix.
func TestHelpListsOnlyNewPaths(t *testing.T) {
	root := command()
	var help bytes.Buffer
	root.SetOut(&help)
	root.SetArgs([]string{"--help"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"group", "config", "reader", "storage"} {
		if !strings.Contains(help.String(), "\n  "+name+" ") {
			t.Errorf("--help does not list %s:\n%s", name, help.String())
		}
	}
	for _, name := range []string{"operator", "user"} {
		if strings.Contains(help.String(), "\n  "+name+" ") {
			t.Errorf("--help lists %s:\n%s", name, help.String())
		}
	}
	visible := runnablePaths(command(), false)
	for _, c := range visible {
		if newPath, _ := movedPath(c.CommandPath()); newPath != "" {
			t.Errorf("%s is visible in --help", c.CommandPath())
		}
	}
	for _, path := range []string{"gonn group apply", "gonn group control checkgroups", "gonn storage expire", "gonn config set", "gonn reader add"} {
		if !slices.ContainsFunc(visible, func(c *cobra.Command) bool { return c.CommandPath() == path }) {
			t.Errorf("%s is not a visible command", path)
		}
	}
}

func movedPath(path string) (newPath, prefix string) {
	for old, moved := range movedPaths {
		if path == old || strings.HasPrefix(path, old+" ") {
			return moved + strings.TrimPrefix(path, old), old
		}
	}
	return "", ""
}

// runnablePaths walks the tree and returns the runnable commands that sit
// at or below a hidden command (hidden true), or that are visible all the
// way down (hidden false).
func runnablePaths(root *cobra.Command, hidden bool) []*cobra.Command {
	var found []*cobra.Command
	var walk func(*cobra.Command, bool)
	walk = func(c *cobra.Command, underHidden bool) {
		underHidden = underHidden || c.Hidden
		if c.Runnable() && underHidden == hidden {
			found = append(found, c)
		}
		for _, child := range c.Commands() {
			if child.Name() != "help" {
				walk(child, underHidden)
			}
		}
	}
	walk(root, false)
	return found
}

// sampleArgs fills every required positional argument of the usage line
// and every required flag, and reads a password from stdin where the
// command takes one. reader limit needs one of its flags.
func sampleArgs(c *cobra.Command) []string {
	var args []string
	for _, field := range strings.Fields(c.Use)[1:] {
		if strings.HasPrefix(field, "<") {
			args = append(args, "sample")
		}
	}
	c.Flags().VisitAll(func(flag *pflag.Flag) {
		if _, required := flag.Annotations[cobra.BashCompOneRequiredFlag]; required {
			args = append(args, "--"+flag.Name, "sample")
		}
	})
	if c.Name() == "limit" && c.Flags().Lookup("reset") != nil {
		args = append(args, "--reset")
	}
	if c.Flags().Lookup("password-file") != nil {
		args = append(args, "--password-file", "-")
	}
	return args
}

func runSample(t *testing.T, site string, requests <-chan []byte, args []string) ([]byte, string) {
	t.Helper()
	root := command()
	var stdout, stderr bytes.Buffer
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	root.SetIn(strings.NewReader("sample-secret\n"))
	root.SetArgs(append([]string{"--site", site}, args...))
	if err := root.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("gonn %v: %v", args, err)
	}
	// A command with JSON output prints the text of the empty data, which
	// differs per command; the others print the reply's text.
	if cmd, _, err := root.Find(args); err != nil || cmd.Annotations[jsonOutputAnnotation] == "" && stdout.String() != "ok\n" {
		t.Fatalf("gonn %v printed %q", args, stdout.String())
	}
	return <-requests, stderr.String()
}

// fakeControlSocket answers every control request for site with the text
// "ok" and empty data, so commands with and without JSON output both
// succeed, and hands the raw request to the test.
func fakeControlSocket(t *testing.T, site string) <-chan []byte {
	t.Helper()
	path := filepath.Join(site, "control.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	if err := os.WriteFile(sitefile.Path(site, control.AddressFile), []byte(path+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	requests := make(chan []byte, 1)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			var raw json.RawMessage
			if err := json.NewDecoder(conn).Decode(&raw); err == nil {
				requests <- raw
				_ = json.NewEncoder(conn).Encode(control.Response{Output: "ok\n", Data: json.RawMessage("{}")})
			}
			_ = conn.Close()
		}
	}()
	return requests
}
