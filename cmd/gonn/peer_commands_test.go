package main

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/control"
)

// peer outbound set sends the settings it is given and no others. With
// only a peer it asks for no password, and empty arguments tell the daemon
// to keep the address, username and password.
func TestPeerOutboundSetSendsWhatItIsGiven(t *testing.T) {
	site := shortControlTestDir(t)
	requests := fakeControlSocket(t, site)
	for _, c := range []struct{ args, want []string }{
		{[]string{"feed", "news.example.net:563", "login", "--password-file", "-"},
			[]string{"feed", "news.example.net:563", "login", "sample-secret"}},
		{[]string{"feed", "news.example.net:563", "login", "--password-file", "-", "--connections", "8"},
			[]string{"feed", "news.example.net:563", "login", "sample-secret", "connections", "8"}},
		{[]string{"feed", "--connections", "8"}, []string{"feed", "", "", "", "connections", "8"}},
		{[]string{"feed", "--connections", "0", "--tls-name", ""}, []string{"feed", "", "", "", "tls-name", "", "connections", "0"}},
		{[]string{"feed", "--paused"}, []string{"feed", "", "", "", "paused", "true"}},
		// The daemon refuses it. Without it, the command would say that all went well.
		{[]string{"feed", "--paused=false"}, []string{"feed", "", "", "", "paused", "false"}},
	} {
		data, _ := runSample(t, site, requests, append([]string{"peer", "outbound", "set"}, c.args...))
		var req control.Request
		if err := json.Unmarshal(data, &req); err != nil {
			t.Fatal(err)
		}
		if req.Action != "peer.outbound.set" || !slices.Equal(req.Args, c.want) {
			t.Errorf("%q sent %s %q; want %q", c.args, req.Action, req.Args, c.want)
		}
	}
}

// Arguments that do not make a whole change are refused before the daemon
// is asked; there is none here.
func TestPeerOutboundSetRefusesAnIncompleteChange(t *testing.T) {
	site := shortControlTestDir(t)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"feed"}, "nothing to change"},
		{[]string{"feed", "news.example.net:563"}, "both the address and the username"},
		{[]string{"feed", "--connections", "8", "--password-file", "-"}, "--password-file needs the address and the username"},
	} {
		root := command()
		root.SetIn(strings.NewReader("sample-secret\n"))
		var errs bytes.Buffer
		code := run(context.Background(), root, append([]string{"--site", site, "peer", "outbound", "set"}, c.args...), &errs)
		if code == 0 || !strings.Contains(errs.String(), c.want) {
			t.Errorf("%q: exit %d, %q; want an error with %q", c.args, code, errs.String(), c.want)
		}
	}
}

// The legacy set commands send what they are given, and ask for no password.
func TestPeerLegacySetSendsWhatItIsGiven(t *testing.T) {
	site := shortControlTestDir(t)
	requests := fakeControlSocket(t, site)
	for _, c := range []struct{ args, want []string }{
		{[]string{"inbound", "set", "inn", "news.example.com", "192.0.2.0/28"},
			[]string{"inn", "from", "news.example.com", "from", "192.0.2.0/28"}},
		{[]string{"inbound", "set", "inn", "192.0.2.1", "--path-identity", "a.example", "--path-identity", "b.example"},
			[]string{"inn", "from", "192.0.2.1", "path-identity", "a.example", "path-identity", "b.example"}},
		{[]string{"outbound", "set", "inn", "news.example.com:433", "--connections", "8"},
			[]string{"inn", "address", "news.example.com:433", "connections", "8"}},
		{[]string{"outbound", "set", "inn", "--path-identity", ""}, []string{"inn", "path-identity", ""}},
		{[]string{"outbound", "set", "inn", "--paused"}, []string{"inn", "paused", "true"}},
		{[]string{"outbound", "set", "inn", "--paused=false"}, []string{"inn", "paused", "false"}},
	} {
		data, _ := runSample(t, site, requests, append([]string{"peer", "legacy"}, c.args...))
		var req control.Request
		if err := json.Unmarshal(data, &req); err != nil {
			t.Fatal(err)
		}
		if req.Action != "peer.legacy."+c.args[0]+".set" || !slices.Equal(req.Args, c.want) {
			t.Errorf("%q sent %s %q; want %q", c.args, req.Action, req.Args, c.want)
		}
	}
	for _, args := range [][]string{{"inbound", "set", "inn"}, {"outbound", "set", "inn"}, {"outbound", "set", "inn", "a", "b"}} {
		if code, _, stderr := runGonn(t, site, append([]string{"peer", "legacy"}, args...)...); code == 0 || stderr == "" {
			t.Errorf("%q: exit %d, %q; want an error", args, code, stderr)
		}
	}
}
