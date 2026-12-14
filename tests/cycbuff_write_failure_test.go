package tests

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// A cycbuff article write that fails with EIO or EROFS marks the buffer
// failed, as a failed sync does (T-08B of the durability epic): later
// filings to it are deferred until a restart, it shows as a failed store,
// and admission goes on. A write that fails for lack of space defers only
// its own filing. These tests use the cycbuff write fault of a gonnfaults
// build on the sync round site, whose only buffer is "default".

// storeFailedGauge returns the gonn_store_failed series, by store.
func (s *syncRoundSite) storeFailedGauge() map[string]string {
	s.t.Helper()
	address := transitTestAddress(s.t, s.control("stats"), "metrics HTTP")
	client := &http.Client{Timeout: daemonGuard()}
	resp, err := client.Get("http://" + address + "/metrics")
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	gauge := map[string]string{}
	for line := range strings.SplitSeq(string(body), "\n") {
		if rest, ok := strings.CutPrefix(line, `gonn_store_failed{store="`); ok {
			store, value, _ := strings.Cut(rest, `"} `)
			gauge[store] = value
		}
	}
	return gauge
}

// offerOnce offers one article on a new connection and expects the code.
func offerOnce(t *testing.T, s *syncRoundSite, id string, code int) {
	t.Helper()
	conn, reader := dialIHAVEPeer(t, s.binary, s.site)
	defer conn.Close()
	offerArticle(t, conn, reader, id, ihaveArticle(id, "local.carried", time.Now(), "", "to the default buffer\r\n"), code)
}

func TestFailedCycbuffWriteFailsTheBufferUntilRestart(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ errno, text string }{
		{"EIO", "input/output error"},
		{"EROFS", "read-only file system"},
	} {
		t.Run(c.errno, func(t *testing.T) {
			s := newAdmissionSite(t)
			setFaults(t, s.site, "write cycbuff:default "+c.errno)
			offerOnce(t, s, "<write-fails@example.net>", 436)
			// The buffer asks for a round at once, and the round reports it.
			waitLogLines(t, s.log, "ERROR sync failed store=cycbuff:default")
			setFaults(t, s.site)
			expectAdmission(t, s, "running", "failed: cycbuff:default (", "cycbuff write failed", c.text)
			if gauge := s.storeFailedGauge(); len(gauge) != 1 || gauge["cycbuff:default"] != "1" {
				t.Fatalf("gonn_store_failed %v; want cycbuff:default at 1 only", gauge)
			}

			// With the fault lifted, the buffer still refuses filings,
			// and readers still retrieve earlier articles.
			for i := range 3 {
				offerOnce(t, s, fmt.Sprintf("<after-write-failed-%d@example.net>", i), 436)
			}
			expectRetrievable(t, s, warmUp)
			expectAdmission(t, s, "running", "cycbuff:default")
			expectLogged(t, s, "admission state changed", 0)
			expectLogged(t, s, "ERROR sync failed store=cycbuff:default", 1)

			s.restart()
			if line := s.admission(); line != "running" {
				t.Fatalf("admission after the restart: %s; want running without failed stores", line)
			}
			if gauge := s.storeFailedGauge(); len(gauge) != 0 {
				t.Fatalf("gonn_store_failed after the restart: %v; want none", gauge)
			}
			expectRetrievable(t, s, warmUp)
			offerOnce(t, s, "<write-fails@example.net>", 235)
			expectRetrievable(t, s, "<write-fails@example.net>")
		})
	}
}

// The sync of a cursor reservation runs inside a filing, not in the
// round. When it fails on an otherwise quiet site, the buffer still has
// the round report it (P2 of the durability review). A reservation of
// 1 KiB makes the 2 KiB article below write and sync the cursor first.
func TestFailedReservationSyncIsReportedOnAQuietSite(t *testing.T) {
	t.Parallel()
	setDaemonEnv(t, "GONN_SPOOL_RESERVE", "1KiB")
	s := newAdmissionSite(t)
	s.waitRounds(2)
	setFaults(t, s.site, "sync cycbuff:default fail")
	conn, reader := dialIHAVEPeer(t, s.binary, s.site)
	defer conn.Close()
	const id = "<reservation-fails@example.net>"
	offerArticle(t, conn, reader, id, ihaveArticle(id, "local.carried", time.Now(), "", strings.Repeat("x", 2048)+"\r\n"), 436)
	waitLogLines(t, s.log, "ERROR sync failed store=cycbuff:default")
	setFaults(t, s.site)
	expectAdmission(t, s, "running", "failed: cycbuff:default (", "cycbuff sync failed", "input/output error")
	if gauge := s.storeFailedGauge(); len(gauge) != 1 || gauge["cycbuff:default"] != "1" {
		t.Fatalf("gonn_store_failed %v; want cycbuff:default at 1 only", gauge)
	}

	// Later rounds neither log it again nor stop admission.
	s.waitRounds(3)
	offerOnce(t, s, "<after-reservation-failed@example.net>", 436)
	expectRetrievable(t, s, warmUp)
	expectLogged(t, s, "ERROR sync failed store=cycbuff:default", 1)
	expectLogged(t, s, "admission state changed", 0)

	s.restart()
	if line := s.admission(); line != "running" {
		t.Fatalf("admission after the restart: %s; want running without failed stores", line)
	}
	again, againReader := dialIHAVEPeer(t, s.binary, s.site)
	defer again.Close()
	offerArticle(t, again, againReader, id, ihaveArticle(id, "local.carried", time.Now(), "", strings.Repeat("x", 2048)+"\r\n"), 235)
	expectRetrievable(t, s, id)
}

func TestCycbuffOutOfSpaceDefersOnlyThatFiling(t *testing.T) {
	t.Parallel()
	s := newAdmissionSite(t)
	for _, errno := range []string{"ENOSPC", "EDQUOT"} {
		id := fmt.Sprintf("<cycbuff-%s@example.net>", strings.ToLower(errno))
		setFaults(t, s.site, "write cycbuff:default "+errno)
		offerOnce(t, s, id, 436)
		setFaults(t, s.site)
		offerOnce(t, s, id, 235)
		expectRetrievable(t, s, id)
	}
	s.waitRounds(2)
	if line := s.admission(); line != "running" {
		t.Fatalf("admission: %s; want running without failed stores", line)
	}
	if gauge := s.storeFailedGauge(); len(gauge) != 0 {
		t.Fatalf("gonn_store_failed: %v; want none", gauge)
	}
	expectLogged(t, s, "sync failed", 0)
	expectRetrievable(t, s, warmUp)
}
