package tests

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// startWithFewFiles restarts the daemon so that it may open only n files.
func (s *syncRoundSite) startWithFewFiles(n int) {
	s.t.Helper()
	s.stop()
	binary := s.binary
	setDaemonEnv(s.t, "TEST_GONN", binary)
	setDaemonEnv(s.t, "TEST_FILES", strconv.Itoa(n))
	s.binary = "testdata/few-files.sh"
	s.start()
	s.binary = binary
}

// alive fails the test if the daemon has ended.
func (s *syncRoundSite) alive() {
	s.t.Helper()
	select {
	case ended := <-s.stopped:
		s.process = nil
		s.t.Fatalf("the daemon ended: %v", ended)
	default:
	}
}

// tryStats runs gonn stats, and returns why it failed.
func (s *syncRoundSite) tryStats() error {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(s.t.Context(), daemonGuard())
	defer cancel()
	output, err := exec.CommandContext(ctx, s.binary, "--site", s.site, "stats").CombinedOutput()
	if ctx.Err() != nil {
		s.t.Fatalf("gonn stats did not finish: %s", output)
	}
	s.alive()
	return err
}

// While gonn has no file left, a command fails. The daemon goes on, and answers again
// when files are free.
func TestTheDaemonOutlastsALackOfFiles(t *testing.T) {
	t.Parallel()
	const files = 200
	s := newSyncRoundSite(t)
	s.control("config", "set", "login.deadline", "10m")
	setDaemonEnv(t, "GONN_MAX_SESSIONS", strconv.Itoa(4*files))
	setDaemonEnv(t, "GONN_MAX_LOGIN_SESSIONS_PER_ADDRESS", strconv.Itoa(4*files))
	s.startWithFewFiles(files)
	address := s.readerAddress("STARTTLS")

	// gonn takes as many as it has files for, and the others wait for it.
	var sessions []net.Conn
	for range files {
		conn := dialTransitTest(t, address)
		defer conn.Close()
		sessions = append(sessions, conn)
	}
	waitUntil(t, "gonn stats to fail without files", func() (bool, any) {
		err := s.tryStats()
		return err != nil, err
	})
	const message = "control socket cannot take a connection"
	waitUntil(t, "the daemon to say so", func() (bool, any) {
		s.alive()
		return s.log.count(message) > 0, s.log.lines()
	})

	for _, conn := range sessions {
		_ = conn.Close()
	}
	waitUntil(t, "gonn stats to work again", func() (bool, any) {
		err := s.tryStats()
		return err == nil, err
	})
	s.alive()
}

// openPage opens a web connection, gets a page over it and leaves it open. It returns
// nil if gonn closes the connection before TLS.
func openPage(t *testing.T, address string, config *tls.Config) net.Conn {
	t.Helper()
	conn := tls.Client(dialTransitTest(t, address), config)
	t.Cleanup(func() { _ = conn.Close() })
	err := conn.Handshake()
	if errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("a web connection got neither an answer nor its end: %v", err)
	}
	if err != nil {
		return nil
	}
	if _, err := io.WriteString(conn, "GET /style.css HTTP/1.1\r\nHost: localhost\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(conn).ReadString('\n'); err != nil || !strings.HasPrefix(line, "HTTP/1.1 200 ") {
		t.Fatalf("the page = %q, %v", line, err)
	}
	return conn
}

// However many web connections are open, peers, readers and commands get in.
func TestAFullWebPortLeavesFilesToTheRest(t *testing.T) {
	t.Parallel()
	// A quarter of the files, since the sessions and the stores leave more.
	const files, forWeb = 400, 100
	s := newSyncRoundSite(t)
	s.offerWebReaders()
	setDaemonEnv(t, "GONN_MAX_SESSIONS", "40")
	s.startWithFewFiles(files)
	address := transitTestAddress(t, s.control("stats"), "management HTTPS")
	config := transitTestCertificate(t, s.site)

	var open []net.Conn
	refused := 0
	for range files {
		if conn := openPage(t, address, config); conn != nil {
			open = append(open, conn)
		} else {
			refused++
		}
	}
	if len(open) != forWeb || refused != files-forWeb {
		t.Errorf("%d web connections open and %d refused; want %d and %d", len(open), refused, forWeb, files-forWeb)
	}

	const id = "<beside-the-web@example.net>"
	peer, fromPeer := dialIHAVEPeer(t, s.binary, s.site)
	defer peer.Close()
	offerArticle(t, peer, fromPeer, id, ihaveArticle(id, "local.carried", time.Now(), "", "body\r\n"), 235)
	reader, fromReader := waitingReader(t, s)
	readerFixtureAuth(t, reader, fromReader, "reader-fixture", "fixture-reader", 281)
	browseLines(t, reader, fromReader, "ARTICLE "+id, "220")

	// The first refusal is logged at once, the others within a minute.
	if lines := waitLogLines(t, s.log, "web connections refused"); !strings.Contains(lines[0], "service=management count=1 over-total=1 over-address=0 addr=127.0.0.1") {
		t.Errorf("logged %q", lines)
	}

	_ = open[0].Close()
	waitUntil(t, "a page when a connection has ended", func() (bool, any) { return openPage(t, address, config) != nil, nil })
}
