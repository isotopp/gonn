package outbound

import (
	"bufio"
	"bytes"
	"net"
	"testing"

	"gonn/internal/peers"
)

// No login goes over a connection without TLS, whoever asks for one.
func TestNoLoginWithoutTLS(t *testing.T) {
	local, remote := net.Pipe()
	defer local.Close()
	defer remote.Close()
	var sent bytes.Buffer
	c := &outboundClient{conn: local, reader: bufio.NewReader(local), writer: bufio.NewWriter(&sent)}
	if err := c.authenticate(peers.Outbound{Username: "login", Password: "fixture-secret"}); err == nil {
		t.Error("the login was sent")
	}
	if err := c.writer.Flush(); err != nil || sent.Len() != 0 {
		t.Errorf("sent %q, %v", sent.String(), err)
	}
}
