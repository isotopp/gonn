package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/sitefile"
)

// The paths of before the operator-interface epic are unknown commands, with
// and without --help, and send the daemon nothing.
func TestOldPathsAreRefused(t *testing.T) {
	site := shortControlTestDir(t)
	requests := replyingSocket(t, site, control.Response{Output: "ok\n"})
	for _, path := range []string{
		"operator", "operator group list", "operator group apply", "operator controlmsg list",
		"operator expire", "operator config show", "user", "user list", "user remove alice",
	} {
		args := strings.Fields(path)
		for _, args := range [][]string{args, append(args, "--help")} {
			code, stdout, stderr := runGonn(t, site, args...)
			if want := `unknown command "` + args[0] + `" for "gonn"`; code != 2 || stdout != "" || !strings.Contains(stderr, want) {
				t.Errorf("gonn %v: exit %d, stdout %q, stderr %q; want exit 2 and %q", args, code, stdout, stderr, want)
			}
		}
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("%d requests reached the daemon", n)
	}
}

// runnablePaths walks the tree and returns its runnable commands.
func runnablePaths(root *cobra.Command) []*cobra.Command {
	var found []*cobra.Command
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		if c.Runnable() {
			found = append(found, c)
		}
		for _, child := range c.Commands() {
			if child.Name() != "help" {
				walk(child)
			}
		}
	}
	walk(root)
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
