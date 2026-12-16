package main

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"gonn/internal/control"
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
