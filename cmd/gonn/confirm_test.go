package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/cobra"

	"gonn/internal/control"
)

// askingPaths are the commands that ask before they delete or discard
// something (US-08), old paths included. A new destructive command must
// be added here, so it shows up in review.
var askingPaths = []string{
	"gonn group apply",
	"gonn group remove",
	"gonn operator group apply",
	"gonn operator group remove",
	"gonn peer inbound remove",
	"gonn peer outbound remove",
	"gonn peer purge",
	"gonn peer remove",
	"gonn reader remove",
	"gonn search disable",
	"gonn storage buffer drain",
	"gonn storage buffer remove",
	"gonn user remove",
}

// Exactly the destructive commands take --yes, which is how a command that
// asks is told not to.
func TestCommandsThatAsk(t *testing.T) {
	var got []string
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		if c.Runnable() && c.Flags().Lookup("yes") != nil {
			got = append(got, c.CommandPath())
		}
		for _, child := range c.Commands() {
			walk(child)
		}
	}
	walk(command())
	slices.Sort(got)
	if !slices.Equal(got, askingPaths) {
		t.Errorf("commands with --yes:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(askingPaths, "\n"))
	}
}

// fakeTerminal answers a prompt with answer and records what it was asked
// and whether the controlling terminal was asked for.
type fakeTerminal struct {
	answer      string
	asked       bytes.Buffer
	opened      bool
	controlling bool
}

func (f *fakeTerminal) open(_ *cobra.Command, controlling bool) (io.ReadWriter, func(), bool) {
	f.opened, f.controlling = true, controlling
	return struct {
		io.Reader
		io.Writer
	}{strings.NewReader(f.answer), &f.asked}, func() {}, true
}

// noTerminal is standard input that is not a terminal, with no controlling
// terminal either.
func noTerminal(*cobra.Command, bool) (io.ReadWriter, func(), bool) { return nil, nil, false }

// recordingControl answers peer.status, search.status and storage.buffer.list with
// data only, as the daemon does, and anything else with ok, and records each
// action with its arguments.
func recordingControl(t *testing.T, site string) func() []string {
	t.Helper()
	path := filepath.Join(site, "control.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	writeControlAddress(t, site, path)
	var mu sync.Mutex
	var actions []string
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			var req control.Request
			if err := json.NewDecoder(conn).Decode(&req); err == nil {
				mu.Lock()
				actions = append(actions, strings.Join(append([]string{req.Action}, req.Args...), " "))
				mu.Unlock()
				resp := control.Response{Output: "ok\n"}
				switch req.Action {
				case "peer.status":
					// As the daemon answers since T-14: data only, no text.
					resp.Output = ""
					resp.Data = json.RawMessage(`{"name":"down","inbound":null,` +
						`"outbound":{"address":"127.0.0.1:1","username":"d","paused":false,"connections":4},` +
						`"outbound_queue_waiting":12,"outbound_in_flight":1}`)
				case "search.status":
					resp.Output = ""
					resp.Data = json.RawMessage(`{"enabled":true,"state":"following","rows":5000}`)
				case "storage.buffer.list":
					// As the daemon answers since T-15: data only, no text.
					resp.Output = ""
					resp.Data = json.RawMessage(`{"metabufs":[{"name":"main","members":["main0","main1"]}],"buffers":[` +
						`{"name":"main0","metabuf":"main","capacity_bytes":1073741824,"state":"retired","auto_remove":true,` +
						`"ready_for_removal":false,"retained_articles":7},` +
						`{"name":"main1","metabuf":"main","capacity_bytes":1073741824,"state":"active","auto_remove":false,` +
						`"ready_for_removal":false,"retained_articles":48211}]}`)
				}
				_ = json.NewEncoder(conn).Encode(resp)
			}
			_ = conn.Close()
		}
	}()
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(actions)
	}
}

// A destructive command asks on a terminal, says what goes, and runs only
// on y or yes; anything else exits 1 and sends nothing that changes the
// site. --yes and standard input that is not a terminal go ahead without
// asking.
func TestConfirmation(t *testing.T) {
	const applyBatch = "add local.new\nremove local.old # gone\nmoderate local.mod true\n  remove   local.older\n"
	for _, tc := range []struct {
		name     string
		args     []string
		stdin    string
		terminal string // the answer; "-" means no terminal
		// prompt is a part of the question; empty means no question.
		prompt      string
		controlling bool
		want        int
		actions     []string
	}{
		{"peer remove, yes", []string{"peer", "remove", "down"}, "", "y\n",
			"Remove peer down, discard its 12 waiting articles and 1 in transfer", false, 0,
			[]string{"peer.status down", "peer.remove down"}},
		{"peer remove, no", []string{"peer", "remove", "down"}, "", "n\n",
			"Remove peer down", false, 1, []string{"peer.status down"}},
		{"peer purge, yes", []string{"peer", "purge", "down"}, "", "yes\n",
			"Discard the 12 articles waiting for peer down", false, 0,
			[]string{"peer.status down", "peer.purge down"}},
		{"peer purge, no", []string{"peer", "purge", "down"}, "", "\n",
			"Discard the 12 articles waiting for peer down", false, 1, []string{"peer.status down"}},
		{"peer outbound remove, no", []string{"peer", "outbound", "remove", "down"}, "", "no\n",
			"Remove the outbound agreement of peer down", false, 1, nil},
		{"peer inbound remove, yes", []string{"peer", "inbound", "remove", "down"}, "", "Y\n",
			"Remove the inbound agreement of peer down", false, 0, []string{"peer.inbound.remove down"}},
		{"buffer drain, yes", []string{"storage", "buffer", "drain", "main1"}, "", "y\n",
			"Expire the 48211 articles in active buffer main1", false, 0,
			[]string{"storage.buffer.list", "storage.buffer.drain main1"}},
		{"buffer drain, no", []string{"storage", "buffer", "drain", "main1"}, "", "yess\n",
			"Expire the 48211 articles in active buffer main1", false, 1, []string{"storage.buffer.list"}},
		{"buffer drain of a retired buffer, no", []string{"storage", "buffer", "drain", "main0"}, "", "n\n",
			"Expire the 7 articles in retired, auto-remove buffer main0", false, 1, []string{"storage.buffer.list"}},
		{"buffer drain of an unlisted buffer, no", []string{"storage", "buffer", "drain", "spare"}, "", "n\n",
			"Expire every article in buffer spare", false, 1, []string{"storage.buffer.list"}},
		{"buffer remove, no", []string{"storage", "buffer", "remove", "main0"}, "", "n\n",
			"Delete buffer main0", false, 1, nil},
		{"reader remove, yes", []string{"reader", "remove", "alice"}, "", "yes\n",
			"Remove reader alice and its post ownership", false, 0, []string{"user.remove alice"}},
		{"reader remove, no", []string{"reader", "remove", "alice"}, "", "",
			"Remove reader alice", false, 1, nil},
		{"old path asks too", []string{"user", "remove", "alice"}, "", "n\n",
			"Remove reader alice", false, 1, nil},
		{"group remove, yes", []string{"group", "remove", "local.old"}, "", "y\n",
			"Stop carrying group local.old", false, 0, []string{"group.remove local.old"}},
		{"group remove, no", []string{"group", "remove", "local.old"}, "", "n\n",
			"Stop carrying group local.old", false, 1, nil},
		{"group apply, yes", []string{"group", "apply"}, applyBatch, "y\n",
			"remove 2 groups: local.old, local.older", true, 0, []string{"group.apply " + applyBatch}},
		{"group apply, no", []string{"group", "apply"}, applyBatch, "n\n",
			"remove 2 groups: local.old, local.older", true, 1, nil},
		{"group apply without removals", []string{"group", "apply"}, "add local.new\n", "n\n",
			"", false, 0, []string{"group.apply add local.new\n"}},
		{"search disable, yes", []string{"search", "disable"}, "", "y\n",
			"Switch search off and delete the header file with its 5000 rows", false, 0,
			[]string{"search.status", "config.set search.enabled false"}},
		{"search disable, no", []string{"search", "disable"}, "", "n\n",
			"Switch search off", false, 1, []string{"search.status"}},
		{"search disable --yes", []string{"search", "disable", "--yes"}, "", "n\n",
			"", false, 0, []string{"config.set search.enabled false"}},
		{"search enable", []string{"search", "enable"}, "", "n\n",
			"", false, 0, []string{"config.set search.enabled true"}},
		{"search rebuild", []string{"search", "rebuild"}, "", "n\n",
			"", false, 0, []string{"search.rebuild"}},
		{"--yes on a terminal", []string{"peer", "remove", "down", "--yes"}, "", "n\n",
			"", false, 0, []string{"peer.remove down"}},
		{"group apply --yes", []string{"group", "apply", "--yes"}, applyBatch, "n\n",
			"", false, 0, []string{"group.apply " + applyBatch}},
		{"not a terminal", []string{"peer", "remove", "down"}, "n\n", "-",
			"", false, 0, []string{"peer.remove down"}},
		{"group apply, no terminal", []string{"group", "apply"}, applyBatch, "-",
			"", false, 0, []string{"group.apply " + applyBatch}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			site := shortControlTestDir(t)
			actions := recordingControl(t, site)
			terminal := &fakeTerminal{answer: tc.terminal}
			open := terminal.open
			if tc.terminal == "-" {
				open = noTerminal
			}
			root := command()
			var stdout, stderr bytes.Buffer
			root.SetOut(&stdout)
			root.SetIn(strings.NewReader(tc.stdin))
			got := run(withTerminal(context.Background(), open), root, append([]string{"--site", site}, tc.args...), &stderr)
			if got != tc.want {
				t.Errorf("gonn %v exited %d, want %d; stderr %q", tc.args, got, tc.want, stderr.String())
			}
			if tc.want == 1 && !strings.HasSuffix(stderr.String(), "gonn: not confirmed; nothing changed\n") {
				t.Errorf("stderr = %q", stderr.String())
			}
			asked := terminal.asked.String()
			switch {
			case tc.prompt == "" && asked != "":
				t.Errorf("asked %q, want no question", asked)
			case tc.prompt != "" && (!strings.Contains(asked, tc.prompt) || !strings.HasSuffix(asked, "? [y/N] ")):
				t.Errorf("asked %q, want it to contain %q and end in ? [y/N]", asked, tc.prompt)
			case tc.prompt != "" && terminal.controlling != tc.controlling:
				t.Errorf("asked on the controlling terminal: %v, want %v", terminal.controlling, tc.controlling)
			}
			if a := actions(); !slices.Equal(a, tc.actions) {
				t.Errorf("sent %q, want %q", a, tc.actions)
			}
		})
	}
}
