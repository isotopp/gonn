package main

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/control"
)

// reader limit sends the limits its flags give, and nothing for the
// others.
func TestReaderLimitSendsTheGivenLimits(t *testing.T) {
	site := shortControlTestDir(t)
	requests := fakeControlSocket(t, site)
	for _, test := range []struct {
		flags []string
		want  []string
	}{
		{[]string{"--posts", "100"}, []string{"alice", "100", ""}},
		{[]string{"--moderated-posts", "0"}, []string{"alice", "", "0"}},
		{[]string{"--posts=0", "--moderated-posts=20"}, []string{"alice", "0", "20"}},
		{[]string{"--reset"}, []string{"alice", "site", "site"}},
	} {
		raw, _ := runSample(t, site, requests, append([]string{"reader", "limit", "alice"}, test.flags...))
		var req control.Request
		if err := json.NewDecoder(bytes.NewReader(raw)).Decode(&req); err != nil {
			t.Fatal(err)
		}
		if req.Action != "user.limit" || !slices.Equal(req.Args, test.want) {
			t.Errorf("reader limit %v sent %s %q; want user.limit %q", test.flags, req.Action, req.Args, test.want)
		}
	}
}

func TestReaderLimitRefusesAnUnclearCommandLine(t *testing.T) {
	site := shortControlTestDir(t)
	requests := replyingSocket(t, site, control.Response{})
	for _, args := range []string{
		"alice", "--posts 5", "alice --posts -1", "alice --posts many", "alice --reset --posts 5", "alice --reset --moderated-posts 5",
	} {
		if code, _, stderr := runGonn(t, site, append([]string{"reader", "limit"}, strings.Fields(args)...)...); code != exitUsage || stderr == "" {
			t.Errorf("reader limit %s: exit %d, stderr %q; want a usage error", args, code, stderr)
		}
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("%d requests reached the daemon", n)
	}
}
