package nntp_test

import (
	"bytes"
	"log/slog"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/counters"
)

// failingListener fails as often as it is told, and then waits until it is closed.
type failingListener struct {
	fails  int
	conns  chan net.Conn
	closed chan struct{}
}

func (l *failingListener) Accept() (net.Conn, error) {
	if l.fails > 0 {
		l.fails--
		return nil, &net.OpError{Op: "accept", Net: "tcp", Err: os.NewSyscallError("accept", syscall.EMFILE)}
	}
	select {
	case conn := <-l.conns:
		return conn, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *failingListener) Close() error   { close(l.closed); return nil }
func (l *failingListener) Addr() net.Addr { return tcpAddress("192.0.2.80") }

// An accept that fails is tried again. The log has the first failure and the end, and
// the numbers have all.
func TestAcceptsThatFail(t *testing.T) {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	s := newTestSite(t, siteOptions{})
	listener := &failingListener{fails: 3, conns: make(chan net.Conn), closed: make(chan struct{})}
	ended := make(chan struct{})
	go func() { s.service.Accept(listener); close(ended) }()
	near, far := net.Pipe()
	defer near.Close()
	listener.conns <- far
	_ = near.SetDeadline(time.Now().Add(closeWait))
	if greeting := make([]byte, 100); func() bool { _, err := near.Read(greeting); return err != nil }() {
		t.Error("no greeting after the accepts that failed")
	}
	_ = listener.Close()
	<-ended
	for _, text := range []string{
		`level=WARN msg="cannot accept connections" service=nntp address=192.0.2.80:`,
		`error="accept tcp: accept: too many open files"`,
		`level=INFO msg="connections are accepted again" service=nntp address=192.0.2.80:`,
	} {
		if n := strings.Count(log.String(), text); n != 1 {
			t.Errorf("%d times %q in\n%s", n, text, log.String())
		}
	}
	if got := s.service.Connections().AcceptFailed; got != 3 {
		t.Errorf("%d failed accepts are counted; want 3", got)
	}
}

func TestRefusedConnectionsAreCountedByReason(t *testing.T) {
	s := legacySite{testSite: newTestSite(t, siteOptions{sessionLimit: 8, loginsPerAddress: 2})}
	same := tcpAddress("198.51.100.1")
	oldest := s.dialFrom(same, false)
	s.dialFrom(same, false)
	s.refusedFrom(same, "Too many sessions waiting for login from your address")
	for range 6 {
		s.readerLogin(281)
	}
	s.refusedFrom(tcpAddress("198.51.100.3"), refusedSessions)
	s.dialFrom(tcpAddress("203.0.113.1"), true).login(feedUser, feedSecret, 281) // It displaces the oldest.
	oldest.expectClosed()

	got := s.service.Connections()
	var refused [len(counters.Refusals)]int64
	refused[counters.RefusedAddress], refused[counters.RefusedFull], refused[counters.RefusedDisplaced] = 1, 1, 1
	if got.Refused != refused {
		t.Errorf("refused %v; want %v, for %v", got.Refused, refused, counters.Refusals)
	}
	if got.Limit != 8 || got.Sessions != [3]int{counters.SessionLogin: 1, counters.SessionReader: 6, counters.SessionPeer: 1} {
		t.Errorf("%v of %d sessions", got.Sessions, got.Limit)
	}
}
