package tests

import (
	"net"
	"strings"
	"testing"
)

// The numbers say who has the sessions, and why others were turned away.
func TestTheNumbersOfTheSessions(t *testing.T) {
	t.Parallel()
	setDaemonEnv(t, "GONN_MAX_SESSIONS", "16")
	s := newSyncRoundSite(t)
	// A connection that nothing holds is closed when its memory is collected.
	var open []net.Conn
	defer func() {
		for _, conn := range open {
			_ = conn.Close()
		}
	}()
	wait := func() {
		conn, _ := waitingReader(t, s)
		open = append(open, conn)
	}
	for range 4 {
		conn, reader := waitingReader(t, s)
		open = append(open, conn)
		readerFixtureAuth(t, conn, reader, "reader-fixture", "fixture-reader", 281)
	}
	for range 2 {
		conn, _ := dialIHAVEPeer(t, s.binary, s.site)
		open = append(open, conn)
	}
	for range 6 {
		wait()
	}
	shows := func(lines ...string) {
		t.Helper()
		waitUntil(t, strings.Join(lines, ", "), func() (bool, any) {
			stats := s.control("stats")
			for _, line := range lines {
				if !strings.Contains(stats, line+"\n") {
					return false, stats
				}
			}
			return true, stats
		})
	}
	shows("nntp sessions login: 6", "nntp sessions reader: 4", "nntp sessions peer: 2", "nntp sessions limit: 16", "nntp connections refused login full: 0")

	wait()
	wait()
	expectRefused(t, s.site, s.readerAddress("implicit TLS"), true, "Too many sessions waiting for login")
	shows("nntp sessions login: 8", "nntp connections refused login full: 1", "nntp connections refused full: 0", "nntp connections refused accept failed: 0")
}
