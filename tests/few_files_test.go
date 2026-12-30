package tests

import (
	"context"
	"net"
	"os/exec"
	"strconv"
	"testing"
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
