package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gonn/internal/control"
	"gonn/internal/sitefile"
)

// gonn exits 0 on success, 1 for a failed operation, 2 for a usage error
// and 3 when the running site cannot be reached (US-07).
func TestExitCodes(t *testing.T) {
	answering := shortControlTestDir(t)
	answerControl(t, answering)
	stopped := shortControlTestDir(t)
	missingSocket := shortControlTestDir(t)
	writeControlAddress(t, missingSocket, filepath.Join(missingSocket, "control.sock"))
	refused := shortControlTestDir(t)
	refusingSocket(t, refused)

	for _, tc := range []struct {
		name string
		site string
		args []string
		want int
		// stderr is a part of what the command writes to standard error;
		// empty means it writes nothing.
		stderr string
	}{
		{"success", answering, []string{"stats"}, 0, ""},
		{"help of a container", answering, []string{"group"}, 0, ""},
		{"--help", answering, []string{"--help"}, 0, ""},
		{"--help of a container", answering, []string{"group", "control", "--help"}, 0, ""},
		{"--help of a command", answering, []string{"stats", "-h"}, 0, ""},
		{"help command", answering, []string{"help", "group"}, 0, ""},
		{"help of an old path", answering, []string{"operator", "--help"}, 0, ""},
		{"refused operation", answering, []string{"group", "remove", "no.such.group"}, 1, "gonn: no group no.such.group\n"},
		{"unknown command", answering, []string{"bogus"}, 2, `unknown command "bogus" for "gonn"`},
		{"unknown subcommand", answering, []string{"group", "bogus"}, 2, `unknown command "bogus" for "gonn group"`},
		{"unknown flag", answering, []string{"stats", "--bogus"}, 2, "unknown flag: --bogus"},
		{"unknown flag of a container", answering, []string{"group", "--bogus"}, 2, "unknown flag: --bogus"},
		{"bad flag value", answering, []string{"group", "control", "list", "--limit", "many"}, 2, `invalid argument "many"`},
		{"too few arguments", answering, []string{"config", "set", "only-key"}, 2, "accepts 2 arg(s), received 1"},
		{"too many arguments", answering, []string{"stats", "extra"}, 2, `unknown command "extra" for "gonn stats"`},
		{"missing required flag", answering, []string{"storage", "buffer", "add", "spool"}, 2, `required flag(s) "size" not set`},
		{"old path, bad arguments", answering, []string{"operator", "group", "remove"}, 2, "accepts 1 arg(s), received 0"},
		{"stopped site", stopped, []string{"stats"}, 3, "gonn: find the running site in " + stopped + " (from --site): "},
		{"missing socket", missingSocket, []string{"reload"}, 3, "gonn: connect to the running site in " + missingSocket + " (from --site): "},
		{"refused connection", refused, []string{"peer", "list"}, 3, "gonn: connect to the running site in " + refused + " (from --site): "},
		{"empty storage path", t.TempDir(), []string{"init", "--storage", ""}, 2, "--storage needs a path"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			root := command()
			root.SetOut(&stdout)
			// Not a terminal, so group remove does not ask (US-08).
			root.SetIn(strings.NewReader(""))
			got := run(context.Background(), root, append([]string{"--site", tc.site}, tc.args...), &stderr)
			if got != tc.want {
				t.Errorf("gonn %v exited %d, want %d; stderr %q", tc.args, got, tc.want, stderr.String())
			}
			if tc.stderr == "" && stderr.Len() != 0 || !strings.Contains(stderr.String(), tc.stderr) {
				t.Errorf("gonn %v stderr = %q, want it to contain %q", tc.args, stderr.String(), tc.stderr)
			}
		})
	}
}

// The codes follow the error types through wrapping, so a command can add
// context to a usage or unreachable error without changing its code.
func TestExitCodeOfWrappedErrors(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want int
	}{
		{nil, 0},
		{errors.New("no group x"), 1},
		{usageErrorf("--output json is not supported by %s", "group list"), 2},
		{fmt.Errorf("group apply: %w", usageErrorf("bad")), 2},
		{unreachable(errors.New("connect: refused")), 3},
		{fmt.Errorf("purge: %w", unreachable(errors.New("connect: refused"))), 3},
	} {
		if got := exitCode(tc.err); got != tc.want {
			t.Errorf("exitCode(%v) = %d, want %d", tc.err, got, tc.want)
		}
	}
	if got := unreachable(errors.New("connect: refused")).Error(); got != "connect: refused" {
		t.Errorf("unreachable changes the text to %q", got)
	}
}

// answerControl answers every control request for site: group.remove with
// an error, as the daemon refuses an unknown group, stats with empty data,
// anything else with ok.
func answerControl(t *testing.T, site string) {
	t.Helper()
	path := filepath.Join(site, "control.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	writeControlAddress(t, site, path)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			var req control.Request
			if err := json.NewDecoder(conn).Decode(&req); err == nil {
				resp := control.Response{Output: "ok\n"}
				switch req.Action {
				case "group.remove":
					resp = control.Response{Error: "no group " + req.Args[0]}
				case "stats":
					resp = control.Response{Data: json.RawMessage("{}")}
				}
				_ = json.NewEncoder(conn).Encode(resp)
			}
			_ = conn.Close()
		}
	}()
}

// refusingSocket leaves a socket file for site that nothing listens on, as
// a daemon that was killed leaves it.
func refusingSocket(t *testing.T, site string) {
	t.Helper()
	path := filepath.Join(site, "control.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	listener.SetUnlinkOnClose(false)
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	writeControlAddress(t, site, path)
}

func writeControlAddress(t *testing.T, site, socket string) {
	t.Helper()
	if err := os.WriteFile(sitefile.Path(site, control.AddressFile), []byte(socket+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
}
