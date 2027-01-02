package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"syscall"
	"testing"

	"github.com/isotopp/gonn/internal/control"
)

// Who asks for a port that gonn itself has must not go and look for another program.
func TestAPortThatGonnItselfUses(t *testing.T) {
	t.Parallel()
	refused := func(address string) error {
		at, err := net.ResolveTCPAddr("tcp", address)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Errorf("bind: %w", &net.OpError{Op: "listen", Net: "tcp", Addr: at, Err: os.NewSyscallError("bind", syscall.EADDRINUSE)})
	}
	starttls, web := port{"nntp.starttls", "127.0.0.1:119"}, port{"web.address", "127.0.0.1:8443"}
	for _, c := range []struct {
		name      string
		now, next []port
		address   string
		want      string // Empty if it is not gonn.
	}{
		{"two of its settings", []port{starttls, web}, []port{starttls, {"web.address", "0.0.0.0:119"}}, "0.0.0.0:119",
			"gonn cannot listen on 0.0.0.0:119 for both nntp.starttls and web.address: each needs a port of its own"},
		{"one takes the port that another gives up", []port{starttls, web}, []port{{"nntp.starttls", "127.0.0.1:1119"}, {"web.address", "[::]:119"}}, "[::]:119",
			"gonn cannot listen on [::]:119 for web.address: gonn itself still does for nntp.starttls. Change both in site.yaml and start gonn again"},
		// gonn takes over its own port, so that something else has one of the addresses.
		{"another program on one of all addresses", []port{starttls, web}, []port{starttls, {"web.address", "0.0.0.0:8443"}}, "0.0.0.0:8443", ""},
		{"another program", []port{starttls, web}, []port{starttls, {"web.address", "127.0.0.1:80"}}, "127.0.0.1:80", ""},
		{"another address with that port", []port{starttls, web}, []port{starttls, {"web.address", "192.0.2.1:119"}}, "192.0.2.1:119", ""},
	} {
		err := refused(c.address)
		got := ownPort(c.now, c.next, err)
		refusal, own := errors.AsType[*control.Refusal](got)
		if own != (c.want != "") || own && refusal.Words != c.want || !errors.Is(got, syscall.EADDRINUSE) {
			t.Errorf("%s: %v", c.name, got)
		}
		if words := wordsForWeb("reload", got); own && words != c.want || !own && words == "" {
			t.Errorf("%s: the web says %q", c.name, words)
		}
	}
}
