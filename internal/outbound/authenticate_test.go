package outbound

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/site"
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

// A peer that delays logins after failures may answer after half a minute, also
// past its own login deadline. gonn waits for that: if it gave up and came again,
// it would wait as long each time.
func TestTheLoginWaitsForASlowAnswer(t *testing.T) {
	dir, files := t.TempDir(), site.TLSSettings{Certificate: "cert.pem", Key: "key.pem"}
	if err := site.GenerateCertificate(dir, files); err != nil {
		t.Fatal(err)
	}
	certificate, err := tls.LoadX509KeyPair(filepath.Join(dir, files.Certificate), filepath.Join(dir, files.Key))
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		local, remote := net.Pipe()
		var peer sync.WaitGroup
		defer peer.Wait()
		defer local.Close()
		peer.Go(func() {
			defer remote.Close()
			server := tls.Server(remote, &tls.Config{Certificates: []tls.Certificate{certificate}})
			lines := bufio.NewReader(server)
			for _, step := range []struct {
				wait  time.Duration
				reply string
			}{{0, "201 ready"}, {0, "381 Password required"}, {50 * time.Second, "281 Authentication accepted"}} {
				if step.reply[0] != '2' || step.wait > 0 {
					if _, err := lines.ReadString('\n'); err != nil {
						return
					}
				}
				time.Sleep(step.wait)
				if _, err := server.Write([]byte(step.reply + "\r\n")); err != nil {
					return
				}
			}
		})
		c := &outboundClient{conn: local, reader: bufio.NewReader(local), writer: bufio.NewWriter(local), closed: make(chan struct{})}
		// The certificate is newer than the clock of the bubble.
		insecure := &tls.Config{InsecureSkipVerify: true}
		if err := c.login(t.Context(), insecure, peers.Outbound{Username: "login", Password: "fixture-secret"}); err != nil {
			t.Error(err)
		}
	})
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
