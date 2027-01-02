package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/spamdesk"
)

// An interrupted try has shown its hits already, asks for no more, says how far it
// came, and fails.
func TestAnInterruptedTry(t *testing.T) {
	site := shortControlTestDir(t)
	path := filepath.Join(site, "control.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	writeControlAddress(t, site, path)
	ctx, interrupt := context.WithCancel(t.Context())
	defer interrupt()
	var asked []string
	served := make(chan struct{})
	go func() {
		defer close(served)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			var request control.Request
			_ = json.NewDecoder(conn).Decode(&request)
			asked = append(asked, strings.Join(request.Args[1:], " "))
			if len(asked) == 3 {
				interrupt() // The answer to this part does not come.
				_, _ = conn.Read(make([]byte, 1))
			} else {
				_ = json.NewEncoder(conn).Encode(control.Response{Data: json.RawMessage(`{"rule":{"name":"casino","field":"body","pattern":"c a"},` +
					`"articles":10,"back_to":"2026-12-30T08:00:00Z","found":1,"before":7,"hits":[{"message_id":"<1@x>","groups":["a.b"]}]}`)})
			}
			_ = conn.Close()
		}
	}()
	root := command()
	var out, failed bytes.Buffer
	root.SetOut(&out)
	code := run(ctx, root, []string{"--site", site, "spam", "rule", "try", "casino"}, &failed)
	_ = listener.Close()
	<-served
	if code != exitFailed || failed.String() != "gonn: interrupted\n" {
		t.Errorf("exit %d, %q", code, failed.String())
	}
	if text := out.String(); strings.Count(text, "<1@x>\n") != 2 || strings.Count(text, "TIME") != 1 ||
		!strings.Contains(text, "hits: 2; looked at 20 articles") || !strings.Contains(text, "\nstopped there;") {
		t.Errorf("printed\n%s", text)
	}
	want := "before=0 name=casino limit=50|before=7 field=body pattern=c a groups= limit=49|before=7 field=body pattern=c a groups= limit=48"
	if got := strings.Join(asked, "|"); got != want {
		t.Errorf("asked for\n%s\nwant\n%s", got, want)
	}
}

func TestATryThatIsRefused(t *testing.T) {
	t.Parallel()
	s := &daemon{desk: spamdesk.New(spamdesk.Options{})}
	for _, args := range [][]string{
		{"days=0", "field=body", "pattern=x"}, {"days=3651", "field=body", "pattern=x"}, {"days=", "field=body", "pattern=x"},
		{"days=7", "field=body", "pattern=("}, {"days=7", "field=body", "pattern=x", "days=8"},
	} {
		if _, err := s.trySpamRule(t.Context(), args); err == nil {
			t.Errorf("%q was taken", args)
		} else if _, words := refusalOf(err); !words {
			t.Errorf("%q: the browser gets no words for %v", args, err)
		}
	}
}
