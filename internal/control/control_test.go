package control_test

import (
	"bufio"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gonn/internal/control"
)

// fakeDaemon listens on a control socket for a site directory, as the
// daemon does: it writes the socket's path to the site's control address
// file. Each connection gets one reply; the raw request line goes to
// requests.
type fakeDaemon struct {
	site     string
	listener *net.UnixListener
	requests chan string
}

// startFakeDaemon answers every request with reply, a raw JSON line.
func startFakeDaemon(t *testing.T, reply string) *fakeDaemon {
	t.Helper()
	// A unix socket path is limited to about 100 bytes; t.TempDir is
	// too long on macOS.
	site, err := os.MkdirTemp("", "control")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(site) })
	path := filepath.Join(site, "c.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	if err := os.WriteFile(filepath.Join(site, control.AddressFile), []byte(path+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	d := &fakeDaemon{site: site, listener: listener, requests: make(chan string, 8)}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(conn).ReadString('\n')
			d.requests <- line
			_, _ = conn.Write([]byte(reply + "\n"))
			_ = conn.Close()
		}
	}()
	return d
}

func TestCallSendsTheRequestAndReturnsTheOutput(t *testing.T) {
	d := startFakeDaemon(t, `{"output":"gonn is running\n"}`)
	output, err := control.Call(t.Context(), d.site, control.Request{Action: "group.add", Args: []string{"local.test", "y"}})
	if err != nil {
		t.Fatal(err)
	}
	if output != "gonn is running\n" {
		t.Fatalf("output = %q", output)
	}
	if got, want := <-d.requests, `{"action":"group.add","args":["local.test","y"]}`+"\n"; got != want {
		t.Fatalf("request = %q, want %q", got, want)
	}
}

// A mail check may take as long as mail.timeout allows.
func TestAMailCheckIsALongAction(t *testing.T) {
	if !control.LongAction("mail.check") {
		t.Error("mail.check must not end at the control deadline")
	}
}

// A storage check reads every page of metadata.sqlite, however large it is.
func TestAStorageCheckIsALongAction(t *testing.T) {
	if !control.LongAction("storage.check") {
		t.Error("storage.check must not end at the control deadline")
	}
}

func TestCallOmitsEmptyArguments(t *testing.T) {
	d := startFakeDaemon(t, `{}`)
	output, err := control.Call(t.Context(), d.site, control.Request{Action: "stats"})
	if err != nil || output != "" {
		t.Fatalf("Call = %q, %v", output, err)
	}
	if got, want := <-d.requests, `{"action":"stats"}`+"\n"; got != want {
		t.Fatalf("request = %q, want %q", got, want)
	}
}

func TestCallReturnsTheDaemonsError(t *testing.T) {
	d := startFakeDaemon(t, `{"output":"ignored","error":"unknown control action \"nope\""}`)
	output, err := control.Call(t.Context(), d.site, control.Request{Action: "nope"})
	if err == nil || err.Error() != `unknown control action "nope"` {
		t.Fatalf("error = %v", err)
	}
	if output != "" {
		t.Fatalf("output with an error = %q", output)
	}
}

func TestCallFailsWithoutARunningSite(t *testing.T) {
	_, err := control.Call(t.Context(), t.TempDir(), control.Request{Action: "stats"})
	if err == nil || !strings.HasPrefix(err.Error(), "find the running site: ") || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("error = %v", err)
	}
}

func TestCallFailsOnADeadSocket(t *testing.T) {
	d := startFakeDaemon(t, `{}`)
	// The address file stays behind when the daemon is gone.
	if err := d.listener.Close(); err != nil {
		t.Fatal(err)
	}
	_, err := control.Call(t.Context(), d.site, control.Request{Action: "stats"})
	if err == nil || !strings.HasPrefix(err.Error(), "connect to the running site: ") {
		t.Fatalf("error = %v", err)
	}
}

func TestCallFailsWhenTheDaemonHangsUpWithoutAnswer(t *testing.T) {
	d := startFakeDaemon(t, ``)
	if _, err := control.Call(t.Context(), d.site, control.Request{Action: "stats"}); err == nil {
		t.Fatal("Call succeeded without a response")
	}
}

func TestExchangeReturnsTheStructuredReply(t *testing.T) {
	d := startFakeDaemon(t, `{"data":{"peers":[]}}`)
	resp, err := control.Exchange(t.Context(), d.site, control.Request{Action: "peer.list"})
	if err != nil {
		t.Fatal(err)
	}
	if string(resp.Data) != `{"peers":[]}` || resp.Output != "" {
		t.Fatalf("reply = %+v", resp)
	}
}

func TestAnUnreachableSiteNamesTheStep(t *testing.T) {
	d := startFakeDaemon(t, `{}`)
	if err := d.listener.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ site, step string }{{t.TempDir(), "find"}, {d.site, "connect to"}} {
		_, err := control.Exchange(t.Context(), tc.site, control.Request{Action: "stats"})
		var unreachable *control.UnreachableError
		if !errors.As(err, &unreachable) || unreachable.Step != tc.step {
			t.Errorf("error for %s step = %v, want an UnreachableError with step %q", tc.step, err, tc.step)
		}
	}
}
