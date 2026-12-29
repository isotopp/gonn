package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/textproto"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// answeringDNS is a DNS server without a network. It has one IPv4 address for
// every name and no IPv6 one.
type answeringDNS struct {
	mu      sync.Mutex
	address [4]byte
}

func (d *answeringDNS) set(last byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.address = [4]byte{192, 0, 2, last}
}

func (d *answeringDNS) dial(context.Context, string, string) (net.Conn, error) {
	client, server := net.Pipe()
	go func() {
		defer server.Close()
		for {
			// As over TCP, each message has its length before it.
			var length [2]byte
			if _, err := io.ReadFull(server, length[:]); err != nil {
				return
			}
			query := make([]byte, binary.BigEndian.Uint16(length[:]))
			if _, err := io.ReadFull(server, query); err != nil {
				return
			}
			answer := d.answer(query)
			if _, err := server.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(answer))), answer...)); err != nil {
				return
			}
		}
	}()
	return client, nil
}

func (d *answeringDNS) answer(query []byte) []byte {
	const header = 12
	end := header + bytes.IndexByte(query[header:], 0) + 1 + 4 // The name, its type and its class.
	isA := query[end-3] == 1
	// The ID, "an answer without error", one question, and no records yet.
	answer := append([]byte{query[0], query[1], 0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0}, query[header:end]...)
	if isA {
		d.mu.Lock()
		defer d.mu.Unlock()
		answer[7] = 1
		// The name as in the question, type A, class IN, a minute, 4 bytes.
		answer = append(answer, 0xc0, header, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4)
		answer = append(answer, d.address[:]...)
	}
	return answer
}

// lockedLog is a log that the test reads while the daemon writes.
type lockedLog struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (l *lockedLog) Write(line []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(line)
}

func (l *lockedLog) has(text string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Contains(l.text.String(), text)
}

// The daemon looks up the names of legacy peers at start, after a command and
// at reload. At start it warns of each legacy peer, and gonn stats lists it. The
// test is not parallel, as it changes the resolver and the log of the process.
func TestDaemonLooksUpLegacyPeers(t *testing.T) {
	dns := &answeringDNS{}
	dns.set(1)
	resolver, logger := net.DefaultResolver, slog.Default()
	log := &lockedLog{}
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: dns.dial}
	slog.SetDefault(slog.New(slog.NewTextHandler(log, nil)))
	defer func() { net.DefaultResolver = resolver; slog.SetDefault(logger) }()

	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	expect := func(step, line string) {
		t.Helper()
		for deadline := time.Now().Add(daemonWait(5 * time.Second)); !log.has(line); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: the log lacks %q", step, line)
			}
		}
	}

	stop := startCertificateTestDaemon(t, site, nil)
	controlTestCommand(t, binary, site, true, "peer", "legacy", "inbound", "set", "inn", "one.example")
	expect("command", "peer=inn host=one.example addresses=192.0.2.1\n")
	stop()

	dns.set(2)
	stop = startCertificateTestDaemon(t, site, nil)
	defer func() { stop() }()
	expect("start", "peer=inn host=one.example addresses=192.0.2.2\n")
	expect("start", `level=WARN msg="legacy peer: its feeds run without TLS and login" peer=inn inbound-from=one.example outbound=""`+"\n")
	if stats := controlTestCommand(t, binary, site, true, "stats"); !strings.Contains(stats, "\nlegacy peer inn inbound: from one.example\n") {
		t.Errorf("gonn stats has no line for the legacy peer:\n%s", stats)
	}

	dns.set(3)
	controlTestCommand(t, binary, site, true, "reload")
	expect("reload", "peer=inn host=one.example addresses=192.0.2.3\n")
}

// The daemon's sessions know a legacy peer by the addresses of the active
// registry. Loopback addresses cannot be a peer's, so the test connects to
// loopback from another address of this host.
func TestDaemonTakesAFeedFromALegacyPeer(t *testing.T) {
	t.Parallel()
	own := ownAddress(t)
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	defer startCertificateTestDaemon(t, site, nil)()
	address := transitTestAddress(t, controlTestCommand(t, binary, site, true, "stats"), "NNTP STARTTLS")
	connect := func() *textproto.Conn {
		t.Helper()
		dialer := net.Dialer{LocalAddr: &net.TCPAddr{IP: own}, Timeout: 5 * time.Second}
		conn, err := dialer.Dial("tcp", address)
		if err != nil {
			t.Skipf("no connection from %s to loopback: %v", own, err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		if err := conn.SetDeadline(time.Now().Add(daemonWait(5 * time.Second))); err != nil {
			t.Fatal(err)
		}
		session := textproto.NewConn(conn)
		if _, _, err := session.ReadCodeLine(201); err != nil {
			t.Fatal(err)
		}
		return session
	}
	offer := func(session *textproto.Conn, code int) {
		t.Helper()
		if err := session.PrintfLine("CHECK <offer@example.net>"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := session.ReadCodeLine(code); err != nil {
			t.Fatal(err)
		}
	}

	offer(connect(), 483)
	controlTestCommand(t, binary, site, true, "peer", "legacy", "inbound", "set", "inn", own.String())
	session := connect()
	offer(session, 238)
	controlTestCommand(t, binary, site, true, "peer", "legacy", "inbound", "set", "inn", "192.0.2.1")
	if line, err := session.ReadLine(); !errors.Is(err, io.EOF) && !errors.Is(err, syscall.ECONNRESET) {
		t.Errorf("after the peer lost the address, its session got %q, %v; want its end", line, err)
	}
	offer(connect(), 483)
}

// ownAddress returns an address of this host that can be a legacy peer's.
func ownAddress(t *testing.T) net.IP {
	t.Helper()
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range addresses {
		if network, ok := address.(*net.IPNet); ok && network.IP.To4() != nil && network.IP.IsGlobalUnicast() {
			return network.IP
		}
	}
	t.Skip("this host has only loopback addresses")
	return nil
}
