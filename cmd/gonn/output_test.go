package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/isotopp/gonn/internal/control"
)

// jsonCommands are the commands with --output json, written out here as
// the source the command tree is checked against (US-09).
var jsonCommands = []string{
	"gonn admin list", "gonn admin log", "gonn config show", "gonn group control key list", "gonn group control key refresh", "gonn group control list", "gonn group control show", "gonn group junk list", "gonn group list", "gonn group show", "gonn group unknown list", "gonn moderators show", "gonn motd show", "gonn peer list", "gonn peer status",
	"gonn reader list", "gonn search status", "gonn spam list", "gonn spam rule list", "gonn spam rule try", "gonn spam show", "gonn spam status", "gonn spam test", "gonn stats", "gonn storage buffer list", "gonn storage rule list",
}

// replyingSocket answers every control request for site with resp and
// counts the requests.
func replyingSocket(t *testing.T, site string, resp control.Response) *atomic.Int64 {
	t.Helper()
	path := filepath.Join(site, "control.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	writeControlAddress(t, site, path)
	requests := new(atomic.Int64)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			var req control.Request
			if err := json.NewDecoder(conn).Decode(&req); err == nil {
				requests.Add(1)
				_ = json.NewEncoder(conn).Encode(resp)
			}
			_ = conn.Close()
		}
	}()
	return requests
}

func runGonn(t *testing.T, site string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errs bytes.Buffer
	root := command()
	root.SetOut(&out)
	code = run(context.Background(), root, append([]string{"--site", site}, args...), &errs)
	return code, out.String(), errs.String()
}

// The client prints both forms from the structured reply: the text form
// with the formatting of the reply's type, the JSON form as one indented
// document with the documented field names.
func TestOutputFormatsTheStructuredReply(t *testing.T) {
	site := shortControlTestDir(t)
	replyingSocket(t, site, control.Response{Data: json.RawMessage(
		`{"peers":[{"name":"down","inbound":null,"outbound":{"address":"news.example.org:563","username":"feed","paused":true,"connections":4,"has_password":true,"tls_mode":"implicit","queue_window_seconds":604800},` +
			`"path_identities":["news.example.org"],"subscription":{"allowed":"*","requested":"comp.*","effective":{"allowed":"*","requested":"comp.*"}},"management_users":["anna"]},` +
			`{"name":"idle","inbound":null,"outbound":null,"path_identities":["idle"],"management_users":[]}]}`)})

	code, stdout, stderr := runGonn(t, site, "peer", "list")
	if code != 0 || stdout != "down\toutbound\nidle\tinactive\n" || stderr != "" {
		t.Errorf("peer list: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	for _, args := range [][]string{{"peer", "list", "--output", "json"}, {"--output", "json", "peer", "list"}, {"peer", "list", "--output=json"}} {
		code, stdout, stderr = runGonn(t, site, args...)
		want := `{
  "peers": [
    {
      "name": "down",
      "legacy": false,
      "inbound": null,
      "outbound": {
        "address": "news.example.org:563",
        "username": "feed",
        "paused": true,
        "connections": 4,
        "has_password": true,
        "tls_mode": "implicit",
        "queue_window_seconds": 604800
      },
      "path_identities": [
        "news.example.org"
      ],
      "spam_report_only": false,
      "subscription": {
        "allowed": "*",
        "requested": "comp.*",
        "effective": {
          "allowed": "*",
          "requested": "comp.*"
        }
      },
      "management_users": [
        "anna"
      ]
    },
    {
      "name": "idle",
      "legacy": false,
      "inbound": null,
      "outbound": null,
      "path_identities": [
        "idle"
      ],
      "spam_report_only": false,
      "subscription": {
        "allowed": "",
        "requested": "",
        "effective": {
          "allowed": "",
          "requested": ""
        }
      },
      "management_users": []
    }
  ]
}
`
		if code != 0 || stdout != want || stderr != "" {
			t.Errorf("gonn %v: exit %d, stdout %s, stderr %q", args, code, stdout, stderr)
		}
	}
	if code, stdout, _ := runGonn(t, site, "peer", "list", "--output", "text"); code != 0 || stdout != "down\toutbound\nidle\tinactive\n" {
		t.Errorf("peer list --output text: exit %d, stdout %q", code, stdout)
	}
}

// A daemon from an older binary answers with text only. The client says
// so instead of printing nothing.
func TestOutputFromAnOlderDaemonIsAnError(t *testing.T) {
	site := shortControlTestDir(t)
	replyingSocket(t, site, control.Response{Output: "gonn is running\n"})
	for _, args := range [][]string{{"stats"}, {"stats", "--output", "json"}, {"peer", "status", "down"}} {
		code, stdout, stderr := runGonn(t, site, args...)
		want := "gonn: the running site sent no data for gonn " + args[0]
		if code != 1 || stdout != "" || !strings.HasPrefix(stderr, want) || !strings.Contains(stderr, "older gonn") {
			t.Errorf("gonn %v: exit %d, stdout %q, stderr %q; want exit 1 and %q", args, code, stdout, stderr, want)
		}
	}
}

// --output json is refused before the daemon is asked by every command
// without JSON output; --output takes only text and json.
func TestOutputJSONIsRefusedWithoutContactingTheDaemon(t *testing.T) {
	site := shortControlTestDir(t)
	requests := replyingSocket(t, site, control.Response{Output: "ok\n"})
	var supported []string
	for _, c := range runnablePaths(command()) {
		path := c.CommandPath()
		args := append(strings.Fields(strings.TrimPrefix(path, "gonn ")), sampleArgs(c)...)
		if slices.Contains(jsonCommands, path) {
			supported = append(supported, path)
			continue
		}
		code, stdout, stderr := runGonn(t, site, append(args, "--output", "json")...)
		want := "gonn: --output json is not supported by " + path + "\n"
		if code != 2 || stdout != "" || stderr != want {
			t.Errorf("gonn %v --output json: exit %d, stdout %q, stderr %q; want exit 2 and %q", args, code, stdout, stderr, want)
		}
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("%d requests reached the daemon", n)
	}
	slices.Sort(supported)
	if !slices.Equal(supported, jsonCommands) {
		t.Errorf("commands with JSON output %v, want %v", supported, jsonCommands)
	}
	code, _, stderr := runGonn(t, site, "stats", "--output", "yaml")
	if want := `invalid argument "yaml" for "--output" flag: must be text or json`; code != 2 || !strings.Contains(stderr, want) {
		t.Errorf("--output yaml: exit %d, stderr %q; want exit 2 and %q", code, stderr, want)
	}
}
