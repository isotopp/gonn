package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/cobra"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/pgpcontrol"
)

// askingPaths are the commands that ask before they delete or discard
// something (US-08). A new destructive command must be added here, so it
// shows up in review.
var askingPaths = []string{
	"gonn admin remove",
	"gonn group apply",
	"gonn group control key import",
	"gonn group control key remove",
	"gonn group junk enable",
	"gonn group remove",
	"gonn group unknown create",
	"gonn peer inbound remove",
	"gonn peer legacy inbound remove",
	"gonn peer legacy outbound remove",
	"gonn peer outbound remove",
	"gonn peer purge",
	"gonn peer remove",
	"gonn reader remove",
	"gonn search disable",
	"gonn spam mode",
	"gonn spam rule add",
	"gonn spam rule set",
	"gonn storage buffer drain",
	"gonn storage buffer remove",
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

const big8KeyFile = "../../internal/controlkeys/keys/big8.asc"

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
				case "controlkey.list":
					resp.Output = ""
					resp.Data = json.RawMessage(`{"keys":[{"fingerprint":"5BB05288BF55194F667DC2AE16262825","key_id":"7536EAB5D3033C99",` +
						`"type":"RSA 1024","created":"1996-05-18T00:00:00Z","user_ids":["de.admin"],"pattern":"de.*","enabled":true}]}`)
				case "group.remove.plan":
					resp.Output = "Readers no longer see it.\n"
				case "spam.drop.plan":
					resp.Output, resp.Data = "", json.RawMessage(`{"buffer_bytes":67108864,"question":"`+spamBufferQuestion(64<<20)+`"}`)
				case "group.junk.plan":
					resp.Output = ""
					bytes := "268435456"
					switch strings.Join(req.Args, " ") {
					case "1GiB":
						bytes = "1073741824"
					case "64KiB": // Its buffer is there.
						bytes = "0"
					}
					resp.Data = json.RawMessage(`{"buffer_bytes":` + bytes + `}`)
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
	big8, err := os.ReadFile(big8KeyFile)
	if err != nil {
		t.Fatal(err)
	}
	key, err := pgpcontrol.ParseKeyFile(big8)
	if err != nil {
		t.Fatal(err)
	}
	importBig8 := "controlkey.import " + base64.StdEncoding.EncodeToString(key.Data) + " comp.*"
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
		{"peer legacy inbound remove, no", []string{"peer", "legacy", "inbound", "remove", "inn"}, "", "no\n",
			"Remove the legacy inbound feed of peer inn", false, 1, nil},
		{"peer legacy outbound remove, yes", []string{"peer", "legacy", "outbound", "remove", "inn"}, "", "y\n",
			"Remove the legacy outbound feed of peer inn", false, 0, []string{"peer.legacy.outbound.remove inn"}},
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
		{"admin remove, yes", []string{"admin", "remove", "kris"}, "", "y\n",
			"Remove admin kris", false, 0, []string{"admin.remove kris"}},
		{"admin remove, no", []string{"admin", "remove", "kris"}, "", "n\n",
			"Remove admin kris", false, 1, nil},
		{"group remove, yes", []string{"group", "remove", "local.old"}, "", "y\n",
			"Readers no longer see it.\nStop carrying group local.old", false, 0, []string{"group.remove.plan local.old", "group.remove local.old"}},
		{"group remove, no", []string{"group", "remove", "local.old"}, "", "n\n",
			"Stop carrying group local.old", false, 1, []string{"group.remove.plan local.old"}},
		{"group apply, yes", []string{"group", "apply"}, applyBatch, "y\n",
			"remove 2 groups: local.old, local.older", true, 0, []string{"group.apply " + applyBatch}},
		{"group apply, no", []string{"group", "apply"}, applyBatch, "n\n",
			"remove 2 groups: local.old, local.older", true, 1, nil},
		{"group apply without removals", []string{"group", "apply"}, "add local.new\n", "n\n",
			"", false, 0, []string{"group.apply add local.new\n"}},
		{"junk enable, yes", []string{"group", "junk", "enable"}, "", "y\n",
			"Make a buffer of 256 MiB on the disk", false, 0,
			[]string{"group.junk.plan", "group.junk.enable"}},
		{"junk enable, no", []string{"group", "junk", "enable", "--size", "1GiB"}, "", "n\n",
			"Make a buffer of 1 GiB on the disk", false, 1, []string{"group.junk.plan 1GiB"}},
		{"junk enable with a buffer there", []string{"group", "junk", "enable", "--size", "64KiB"}, "", "n\n",
			"", false, 0, []string{"group.junk.plan 64KiB", "group.junk.enable 64KiB"}},
		{"junk enable --yes", []string{"group", "junk", "enable", "--yes"}, "", "n\n",
			"", false, 0, []string{"group.junk.enable"}},
		{"junk enable, no terminal", []string{"group", "junk", "enable"}, "", "-",
			"", false, 0, []string{"group.junk.enable"}},
		{"junk disable", []string{"group", "junk", "disable"}, "", "n\n",
			"", false, 0, []string{"group.junk.disable"}},
		{"spam mode drop, yes", []string{"spam", "mode", "binary", "drop"}, "", "y\n",
			"Make a buffer of 64 MiB on the disk for copies of dropped articles", false, 0,
			[]string{"spam.drop.plan", "spam.drop 67108864 config.set spam.binary drop"}},
		{"spam mode drop, no", []string{"spam", "mode", "binary", "drop"}, "", "n\n",
			"Make a buffer of 64 MiB", false, 1, []string{"spam.drop.plan"}},
		{"spam mode drop --yes", []string{"spam", "mode", "binary", "drop", "--yes"}, "", "n\n",
			"", false, 0, []string{"spam.drop any config.set spam.binary drop"}},
		{"spam mode report", []string{"spam", "mode", "binary", "report"}, "", "n\n",
			"", false, 0, []string{"config.set spam.binary report"}},
		{"spam rule set to drop, yes", []string{"spam", "rule", "set", "casino", "--action", "drop"}, "", "y\n",
			"Make a buffer of 64 MiB on the disk for copies of dropped articles", false, 0,
			[]string{"spam.drop.plan", "spam.drop 67108864 spam.rule.set casino action=drop"}},
		{"spam rule set to drop, no", []string{"spam", "rule", "set", "casino", "--action", "drop"}, "", "n\n",
			"Make a buffer of 64 MiB", false, 1, []string{"spam.drop.plan"}},
		{"spam rule set to drop --yes", []string{"spam", "rule", "set", "casino", "--action", "drop", "--yes"}, "", "n\n",
			"", false, 0, []string{"spam.drop any spam.rule.set casino action=drop"}},
		{"spam rule add that drops, yes", []string{"spam", "rule", "add", "x", "--field", "from", "--pattern", "y", "--action", "drop"}, "", "y\n",
			"Make a buffer of 64 MiB", false, 0,
			[]string{"spam.drop.plan", "spam.drop 67108864 spam.rule.add x action=drop field=from pattern=y"}},
		{"spam rule add that drops, no", []string{"spam", "rule", "add", "x", "--field", "from", "--pattern", "y", "--action", "drop"}, "", "n\n",
			"Make a buffer of 64 MiB", false, 1, []string{"spam.drop.plan"}},
		{"spam rule add that drops --yes", []string{"spam", "rule", "add", "x", "--field", "from", "--pattern", "y", "--action", "drop", "--yes"}, "", "n\n",
			"", false, 0, []string{"spam.drop any spam.rule.add x action=drop field=from pattern=y"}},
		{"spam rule add that reports", []string{"spam", "rule", "add", "x", "--field", "from", "--pattern", "y"}, "", "n\n",
			"", false, 0, []string{"spam.rule.add x field=from pattern=y"}},
		{"search disable, yes", []string{"search", "disable"}, "", "y\n",
			"Switch search off and delete the header file with its 5000 rows", false, 0,
			[]string{"search.status", "config.set search.enabled false"}},
		{"an answer without its end is none", []string{"search", "disable"}, "", "y",
			"Switch search off", false, 1, []string{"search.status"}},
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
		{"key remove, yes", []string{"group", "control", "key", "remove", "16262825"}, "", "y\n",
			"Remove key 5BB05288BF55194F667DC2AE16262825 (de.admin) for de.*, on", false, 0,
			[]string{"controlkey.list", "controlkey.remove 16262825"}},
		{"key remove, no", []string{"group", "control", "key", "remove", "16262825"}, "", "n\n",
			"Remove key 5BB05288BF55194F667DC2AE16262825", false, 1, []string{"controlkey.list"}},
		{"key import, no", []string{"group", "control", "key", "import", big8KeyFile, "--pattern", "comp.*"}, "", "n\n",
			"Fingerprint: 8E181BEF0BE638962C1A5C98FAFE7B550C18C8B7\nType:        RSA 4096, created 2021-03-14\n" +
				"User IDs:    news.announce.newgroups\nLet this key sign control messages for comp.*", false, 1, []string{"controlkey.list"}},
		{"key import from standard input, yes", []string{"group", "control", "key", "import", "-", "--pattern", "comp.*"}, string(big8), "y\n",
			"Let this key sign control messages for comp.*", true, 0, []string{"controlkey.list", importBig8}},
		{"key import --yes", []string{"group", "control", "key", "import", big8KeyFile, "--pattern", "comp.*", "--yes"}, "", "n\n",
			"", false, 0, []string{importBig8}},
		{"key import, no terminal", []string{"group", "control", "key", "import", "-", "--pattern", "comp.*"}, string(big8), "-",
			"", false, 0, []string{importBig8}},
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
			// The end of the input ends the line of the question.
			asked := strings.TrimSuffix(terminal.asked.String(), "\n")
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

// What is wrong with a key is said before anything is asked.
func TestKeyImportIsRefusedBeforeTheQuestion(t *testing.T) {
	for _, tc := range []struct {
		args []string
		code int
		want string
		sent []string
	}{
		{[]string{big8KeyFile}, 2, "--pattern is required", nil},
		{[]string{big8KeyFile, "--pattern", ""}, 1, "selects no group", nil},
		{[]string{big8KeyFile, "--pattern", "*"}, 1, "all groups", nil},
		{[]string{"confirm_test.go", "--pattern", "de.*"}, 1, "confirm_test.go: ", nil},
		{[]string{"-", "--pattern", "de.*"}, 1, "standard input: ", nil},
		{[]string{deKeyFile, "--pattern", "de.comp.*"}, 1, "there already: 5BB05288BF55194F667DC2AE16262825 (de.admin) for de.*, on", []string{"controlkey.list"}},
	} {
		site := shortControlTestDir(t)
		actions := recordingControl(t, site)
		terminal := &fakeTerminal{answer: "y\n"}
		root := command()
		root.SetIn(strings.NewReader(""))
		var stderr bytes.Buffer
		code := run(withTerminal(context.Background(), terminal.open), root, append([]string{"--site", site, "group", "control", "key", "import"}, tc.args...), &stderr)
		if code != tc.code || !strings.Contains(stderr.String(), tc.want) || terminal.asked.Len() != 0 || !slices.Equal(actions(), tc.sent) {
			t.Errorf("import %q: exit %d, %q, asked %q, sent %q", tc.args, code, stderr.String(), terminal.asked.String(), actions())
		}
	}
}

// withTerminal makes the commands run with ctx ask on the terminals open
// returns, in place of the real ones.
func withTerminal(ctx context.Context, open terminalOpener) context.Context {
	return context.WithValue(ctx, terminalKey{}, open)
}
