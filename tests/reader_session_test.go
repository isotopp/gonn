package tests

import (
	"net/http"
	"testing"
)

// A session of the web newsreader ends when its account is disabled. Failed
// logins over NNTP and the web count together.
func TestWebReaderSession(t *testing.T) {
	t.Parallel()
	setDaemonEnv(t, "GONN_LOGIN_DELAY_AFTER", "100")
	setDaemonEnv(t, "GONN_LOGIN_LOCKOUT_AFTER", "3")
	s := newSyncRoundSite(t)
	s.offerWebReaders()
	device := s.webDevice()

	device.login("fixture-reader", http.StatusOK)
	s.control("reader", "disable", "reader-fixture")
	device.call(http.StatusUnauthorized, "GET", "session", "")
	s.control("reader", "enable", "reader-fixture")

	// Disabling ends also a session that asks for nothing meanwhile.
	device.login("fixture-reader", http.StatusOK)
	s.control("reader", "disable", "reader-fixture")
	s.control("reader", "enable", "reader-fixture")
	device.call(http.StatusUnauthorized, "GET", "session", "")

	for range 2 {
		conn, reader := connectReaderFixture(t, s.site, s.readerAddress("implicit TLS"), false)
		readerFixtureAuth(t, conn, reader, "reader-fixture", "wrong", 481)
		_ = conn.Close()
	}
	device.login("wrong", http.StatusUnauthorized)
	device.login("fixture-reader", http.StatusTooManyRequests)
}
