package tests

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/nntpwire"
	"github.com/isotopp/gonn/internal/spool"
)

func TestOutboundIHAVEVerifiesTLSAndPreservesMIME(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	fixture := newDownstreamFixture(t, true, nil)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
	controlTestCommand(t, binary, site, true, "config", "set", "path-identity", "relay.example.net")
	setDownstream(t, binary, site, fixture.address, "--tls-mode", "starttls", "--tls-ca", fixture.ca, "--tls-name", "untrusted.example.net")
	subscribeDownstream(t, binary, site)

	const id = "<exact.mime@example.net>"
	const xref = "xReF: upstream.example local.carried:1\r\n local.extra:2\r\n"
	const extra = "Distribution: local\r\nContent-Transfer-Encoding: quoted-printable\r\n" +
		"Cancel-Lock: sha256:lock-token\r\nCancel-Key: sha256:key-token\r\n"
	raw := ihaveArticle(id, "local.carried,local.extra", time.Now(), extra+xref,
		".first line\r\n..already dotted\r\nQuoted=20printable=20body\r\n")
	raw = strings.Replace(raw, "Subject: Fixture\r\n", "sUbJeCt: Fixture\r\n\t folded detail\r\n", 1)

	in, reader := dialIHAVEPeer(t, binary, site)
	defer in.Close()
	offerArticle(t, in, reader, id, raw, 235)
	failed := fixture.receive(t)
	if failed.kind != "tls-rejected" {
		t.Fatalf("mis-trusted peer reached %s, want TLS handshake failure: %v", failed.kind, failed.err)
	}
	setDownstream(t, binary, site, fixture.address, "--tls-name", "localhost")
	var delivered downstreamObservation
	for delivered.kind == "" || delivered.kind == "tls-rejected" {
		delivered = fixture.receive(t)
	}
	if delivered.kind != "article" || delivered.id != id {
		t.Fatalf("downstream observation = %+v", delivered)
	}
	want := relayedArticle(raw, "relay.example.net")
	want = strings.Replace(want, xref, "", 1)
	if !bytes.Equal(delivered.raw, []byte(want)) {
		t.Fatalf("received article = %q, want byte-exact %q", delivered.raw, want)
	}
	waitDownstreamQueueEmpty(t, site)
}

func TestOutboundIHAVESkipsWrappedBody(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	buffer := filepath.Join(site, "storage", "default.cycbuff")
	if err := os.Remove(buffer); err != nil {
		t.Fatal(err)
	}
	if err := spool.Create(buffer, 16<<10); err != nil {
		t.Fatal(err)
	}
	fixture := newDownstreamFixture(t, false, nil)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
	setDownstream(t, binary, site, "127.0.0.1:1", "--tls-ca", fixture.ca)
	subscribeDownstream(t, binary, site)

	const old = "<wrapped-away@example.net>"
	const latest = "<still-available@example.net>"
	in, reader := dialIHAVEPeer(t, binary, site)
	defer in.Close()
	body := strings.Repeat("x", 3000) + "\r\n"
	offerArticle(t, in, reader, old, ihaveArticle(old, "local.carried", time.Now(), "", body), 235)
	offerArticle(t, in, reader, latest, ihaveArticle(latest, "local.carried", time.Now(), "", body), 235)
	setDownstream(t, binary, site, fixture.address)
	event := fixture.receive(t)
	if event.kind != "article" || event.id != latest {
		t.Fatalf("unexpected downstream transfer: %+v", event)
	}
	waitDownstreamQueueEmpty(t, site)
	select {
	case extra := <-fixture.events:
		t.Fatalf("wrapped article reached downstream: %+v", extra)
	default:
	}
}

// TestOutboundIHAVESettlesOnlyTerminalResponses checks end to end that a
// terminal IHAVE reply removes the article from the peer's queue and
// a deferral keeps it there for a retry. The internal/outbound package
// tests cover each reply code.
func TestOutboundIHAVESettlesOnlyTerminalResponses(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	const accepted = "<accepted-downstream@example.net>"
	const deferred = "<deferred-downstream@example.net>"
	fixture := newDownstreamFixture(t, false, map[string]int{deferred: 436})
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
	setDownstream(t, binary, site, "127.0.0.1:1", "--tls-ca", fixture.ca)
	subscribeDownstream(t, binary, site)

	in, reader := dialIHAVEPeer(t, binary, site)
	defer in.Close()
	for _, id := range []string{deferred, accepted} {
		offerArticle(t, in, reader, id, ihaveArticle(id, "local.carried", time.Now(), "", "fixture\r\n"), 235)
	}
	setDownstream(t, binary, site, fixture.address)
	for _, want := range []struct{ id, kind string }{{deferred, "offer"}, {accepted, "article"}} {
		if event := fixture.receive(t); event.id != want.id || event.kind != want.kind {
			t.Fatalf("delivery order or body handoff differs for %s: %+v", want.id, event)
		}
	}
	// Waiting for a retry proves the previous batch had time to settle.
	if event := fixture.receive(t); event.id != deferred || event.kind != "offer" {
		t.Fatalf("retry was not the one deferred entry: %+v", event)
	}
	waitUntil(t, "a sync round to save that only the deferred article is left", func() (bool, any) {
		ids := queuedIDs(t, peerQueuePath(site, "down"))
		return len(ids) == 1 && ids[0] == deferred, ids
	})
}

type downstreamObservation struct {
	kind string
	id   string
	raw  []byte
	err  error
}

type downstreamFixture struct {
	address string
	ca      string
	events  chan downstreamObservation
	// has, if set, is the history of the downstream: it refuses what it has.
	has *sync.Map
}

func newDownstreamFixture(t *testing.T, startTLS bool, responses map[string]int) downstreamFixture {
	t.Helper()
	return newDownstreamWireFixture(t, startTLS, func(f downstreamFixture, conn net.Conn, reader *bufio.Reader) {
		f.serveIHAVE(conn, reader, responses)
	})
}

type downstreamWireSession func(downstreamFixture, net.Conn, *bufio.Reader)

func newDownstreamWireFixture(t *testing.T, startTLS bool, wire downstreamWireSession) downstreamFixture {
	t.Helper()
	cert, key := newCertificateFixture(t)
	certificate, err := tls.X509KeyPair(cert, key)
	if err != nil {
		t.Fatal(err)
	}
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, cert, 0600); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	fixture := downstreamFixture{address: listener.Addr().String(), ca: ca, events: make(chan downstreamObservation, 32)}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			fixture.serve(conn, startTLS, certificate, wire)
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		select {
		case <-done:
		case <-time.After(daemonGuard()):
			t.Error("downstream fixture did not stop")
		}
	})
	return fixture
}

func (f downstreamFixture) serve(conn net.Conn, startTLS bool, certificate tls.Certificate, wire downstreamWireSession) {
	defer conn.Close()
	report := func(step string, err error) {
		f.events <- downstreamObservation{kind: step, err: err}
	}
	_ = conn.SetDeadline(time.Now().Add(daemonGuard()))
	reader := bufio.NewReader(conn)
	if startTLS {
		_, _ = io.WriteString(conn, "201 Downstream fixture\r\n")
		line, err := reader.ReadString('\n')
		if err != nil || line != "STARTTLS\r\n" {
			report("unexpected-pre-TLS-command", err)
			return
		}
		_, _ = io.WriteString(conn, "382 Ready for TLS\r\n")
	}
	secured := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS12})
	if err := secured.Handshake(); err != nil {
		report("tls-rejected", err)
		return
	}
	reader.Reset(secured)
	if !startTLS {
		_, _ = io.WriteString(secured, "201 Downstream fixture\r\n")
	}
	if err := expectFixtureCommand(reader, "AUTHINFO USER remote-login\r\n"); err != nil {
		report("unexpected-username", err)
		return
	}
	_, _ = io.WriteString(secured, "381 Password required\r\n")
	if err := expectFixtureCommand(reader, "AUTHINFO PASS fixture-outbound\r\n"); err != nil {
		report("unexpected-password", err)
		return
	}
	_, _ = io.WriteString(secured, "281 Authenticated\r\n")
	// gonn may keep the session as long as the test takes. It ends with the daemon.
	_ = conn.SetDeadline(time.Time{})
	wire(f, secured, reader)
}

func (f downstreamFixture) serveIHAVE(secured net.Conn, reader *bufio.Reader, responses map[string]int) {
	report := func(step string, err error) {
		f.events <- downstreamObservation{kind: step, err: err}
	}
	for {
		line, err := reader.ReadString('\n')
		if errors.Is(err, io.EOF) {
			return
		}
		if err != nil {
			report("read-offer", err)
			return
		}
		if line == "CAPABILITIES\r\n" {
			_, _ = io.WriteString(secured, "101 Capabilities\r\nVERSION 2\r\nIHAVE\r\n.\r\n")
			continue
		}
		id, found := strings.CutPrefix(strings.TrimSuffix(line, "\r\n"), "IHAVE ")
		if !found {
			report("unexpected-command", nil)
			return
		}
		response := responses[id]
		if f.has != nil {
			if _, found := f.has.Load(id); found {
				response = 435
			}
		}
		if response == 435 || response == 436 {
			_, _ = fmt.Fprintf(secured, "%d Fixture offer response\r\n", response)
			f.events <- downstreamObservation{kind: "offer", id: id}
			continue
		}
		_, _ = io.WriteString(secured, "335 Send article\r\n")
		raw, err := nntpwire.ReadArticle(reader, 128<<10)
		if err != nil {
			report("read-article", err)
			return
		}
		if response == 0 {
			response = 235
		}
		if f.has != nil {
			f.has.Store(id, true)
		}
		_, _ = fmt.Fprintf(secured, "%d Fixture transfer response\r\n", response)
		f.events <- downstreamObservation{kind: "article", id: id, raw: raw}
	}
}

func expectFixtureCommand(reader *bufio.Reader, want string) error {
	line, err := reader.ReadString('\n')
	if err != nil {
		return err
	}
	if line != want {
		return errors.New("unexpected authenticated NNTP command")
	}
	return nil
}

func (f downstreamFixture) receive(t *testing.T) downstreamObservation {
	t.Helper()
	select {
	case event := <-f.events:
		return event
	case <-time.After(daemonGuard()):
		t.Fatal("no outbound delivery event")
		return downstreamObservation{}
	}
}

func setDownstream(t *testing.T, binary, site, address string, options ...string) {
	t.Helper()
	password := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(password, []byte("fixture-outbound\n"), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"peer", "outbound", "set", "down", address, "remote-login", "--password-file", password}
	controlTestCommand(t, binary, site, true, append(args, options...)...)
}

func subscribeDownstream(t *testing.T, binary, site string) {
	t.Helper()
	runSubscriptionCLI(t, binary, site, true, "limit", "down", "*")
	runSubscriptionCLI(t, binary, site, true, "request", "down", "*")
}

func waitDownstreamQueueEmpty(t *testing.T, site string) {
	t.Helper()
	// An article can go into transfer between the two counts of a status, and
	// then be in neither, so two in a row must be empty.
	empty := 0
	waitUntil(t, "an empty outbound queue", func() (bool, any) {
		status := controlTestCommand(t, buildControlTestBinary(t), site, true, "peer", "status", "down")
		if strings.Contains(status, "outbound queue: 0 waiting\noutbound in flight: 0\n") {
			empty++
		} else {
			empty = 0
		}
		return empty == 2, status
	})
}
