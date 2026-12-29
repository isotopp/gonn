package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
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
// at reload. It is not parallel, as it changes the resolver and the log of the
// process.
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

	dns.set(3)
	controlTestCommand(t, binary, site, true, "reload")
	expect("reload", "peer=inn host=one.example addresses=192.0.2.3\n")
}
