package outbound

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"gonn/internal/peers"
)

// No login goes over a connection without TLS, whoever asks for one.
func TestNoLoginWithoutTLS(t *testing.T) {
	local, remote := net.Pipe()
	defer local.Close()
	defer remote.Close()
	// Nobody answers, so a login that was sent must not wait for a reply.
	if err := local.SetDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	var sent bytes.Buffer
	c := &outboundClient{conn: local, reader: bufio.NewReader(local), writer: bufio.NewWriter(&sent)}
	if err := c.authenticate(peers.Outbound{Username: "login", Password: "fixture-secret"}); err == nil {
		t.Error("the login was sent")
	}
	if err := c.writer.Flush(); err != nil || sent.Len() != 0 {
		t.Errorf("sent %q, %v", sent.String(), err)
	}
}

// The resolver gets the name of a legacy peer with a dot at its end, and the
// error for the log has it as the operator gave it. The test is not parallel,
// as it changes the resolver of the process.
func TestLegacyLookupErrorHasTheNameAsGiven(t *testing.T) {
	previous := net.DefaultResolver
	defer func() { net.DefaultResolver = previous }()
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("no server here")
	}}
	_, err := dialLegacy(t.Context(), peers.LegacyOutbound{Host: "news.example.com"})
	if err == nil || !strings.Contains(err.Error(), "lookup news.example.com: ") && !strings.Contains(err.Error(), "lookup news.example.com on ") {
		t.Errorf("the error is %v", err)
	}
}
