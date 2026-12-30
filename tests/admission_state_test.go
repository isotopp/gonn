package tests

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// gonn keeps one admission state (T-08 of the durability epic). While the
// article store has no space, it is disk_full (full_disk_test.go). A permanent failure of the article store or of the
// metadata database sets failed, which only a restart clears. A failed cycbuff or peer queue
// shows in the admission line but leaves admission alone. These tests use
// the fault hooks of a gonnfaults build on the sync round site, whose
// downstream "down" is paused and queues every article.

// warmUp is the article newFaultSite files before each test.
const warmUp = "<warm-up-0000@example.net>"

// admissionStates are the values of the admission gauge's state label.
var admissionStates = []string{"running", "disk_full", "low_space", "failed"}

// newAdmissionSite is the fault site with the plain metrics listener. Every
// fault is lifted before the daemon stops, so that a test that fails while
// a fault is set does not fail the final round too.
func newAdmissionSite(t *testing.T) *syncRoundSite {
	t.Helper()
	s := newFaultSite(t)
	t.Cleanup(func() { setFaults(t, s.site) })
	s.control("config", "set", "metrics.address", "127.0.0.1:0")
	s.control("config", "set", "metrics.enabled", "true")
	return s
}

// admission returns the admission line of gonn stats.
func (s *syncRoundSite) admission() string {
	s.t.Helper()
	return statsLine(s.t, s.control("stats"), "admission")
}

// admissionGauge returns the value of each gonn_admission_state series.
func (s *syncRoundSite) admissionGauge() map[string]string {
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
		if rest, ok := strings.CutPrefix(line, `gonn_admission_state{state="`); ok {
			state, value, _ := strings.Cut(rest, `"} `)
			gauge[state] = value
		}
	}
	return gauge
}

// isState reports whether an admission line names the state.
func isState(line, state string) bool {
	return line == state || strings.HasPrefix(line, state+";")
}

// waitAdmission waits until the admission line names the state, and
// returns the line.
func waitAdmission(t *testing.T, s *syncRoundSite, state string) string {
	t.Helper()
	var line string
	waitUntil(t, "admission state "+state, func() (bool, any) {
		line = s.admission()
		return isState(line, state), line
	})
	return line
}

// expectAdmission checks the admission line, which must name the state
// and contain each of parts, and that the gauge has the state at 1 and
// every other state at 0.
func expectAdmission(t *testing.T, s *syncRoundSite, state string, parts ...string) {
	t.Helper()
	line := s.admission()
	if !isState(line, state) {
		t.Fatalf("admission: %s; want %s", line, state)
	}
	for _, part := range parts {
		if !strings.Contains(line, part) {
			t.Fatalf("admission: %s; want it to contain %q", line, part)
		}
	}
	gauge := s.admissionGauge()
	for _, name := range admissionStates {
		want := "0"
		if name == state {
			want = "1"
		}
		if gauge[name] != want {
			t.Fatalf("gonn_admission_state %v; want %s at 1 and the others at 0", gauge, state)
		}
	}
	if len(gauge) != len(admissionStates) {
		t.Fatalf("gonn_admission_state %v; want one series per state", gauge)
	}
}

// expectLogged checks that exactly n logged lines contain message, after
// waiting for the n to arrive.
func expectLogged(t *testing.T, s *syncRoundSite, message string, n int) {
	t.Helper()
	if n > 0 {
		waitLogged(t, s.log, message, n)
	}
	if got := s.log.count(message); got != n {
		t.Fatalf("logged %q %d times, want %d:\n%s", message, got, n, strings.Join(s.log.lines(), "\n"))
	}
}

// expectRetrievable checks that a reader can still read the article.
func expectRetrievable(t *testing.T, s *syncRoundSite, id string) {
	t.Helper()
	conn, read := s.newsreader()
	defer conn.Close()
	browseLines(t, conn, read, "ARTICLE "+id, "220")
}

// restart stops the daemon cleanly and starts it again.
func (s *syncRoundSite) restart() {
	s.t.Helper()
	s.stop()
	s.start()
}

// waitDelivered waits until the downstream fixture received the article.
func waitDelivered(t *testing.T, s *syncRoundSite, id string) {
	t.Helper()
	deadline := time.After(daemonGuard())
	for {
		select {
		case event := <-s.downstream.events:
			if event.kind == "article" && event.id == id {
				return
			}
			if event.err != nil {
				t.Fatalf("downstream %s: %v", event.kind, event.err)
			}
		case <-deadline:
			t.Fatalf("%s was not delivered", id)
		}
	}
}

func TestAFailedStoreStopsAdmissionUntilRestart(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		store, fault, text string
		// fail makes the fault take effect.
		fail func(t *testing.T, s *syncRoundSite)
	}{
		{"articles", "sync articles fail", "input/output error", changeUnsynced("articles")},
		{"articles", "write articles EIO", "injected EIO", offerDeferred},
		{"articles", "write articles EROFS", "injected EROFS", offerDeferred},
		// Filing does not write the metadata database. A new group does.
		{"metadata", "sync metadata fail", "input/output error", changeUnsynced("metadata")},
		{"metadata", "write metadata EIO", "injected EIO", addGroup},
		{"metadata", "write metadata EROFS", "injected EROFS", addGroup},
	} {
		t.Run(c.fault, func(t *testing.T) {
			t.Parallel()
			reason := map[string]string{"articles": "article store failed", "metadata": "metadata database failed"}[c.store]
			s := newAdmissionSite(t)
			setFaults(t, s.site, c.fault)
			c.fail(t, s)
			waitAdmission(t, s, "failed")
			// Only a restart clears the state, so lift the fault now.
			setFaults(t, s.site)
			expectAdmission(t, s, "failed", "reason: "+reason, "failed: "+c.store+" (", c.text)
			failedLine := "ERROR admission state changed state=failed"
			lines := waitLogLines(t, s.log, failedLine)
			if len(lines) != 1 || !strings.Contains(lines[0], "store="+c.store) || !strings.Contains(lines[0], c.text) {
				t.Fatalf("want one error for the failed state, with the store and error, got:\n%s", strings.Join(s.log.lines(), "\n"))
			}

			// Offers are deferred and posts refused.
			conn, reader := dialIHAVEPeer(t, s.binary, s.site)
			defer conn.Close()
			sendNNTPCommand(t, conn, reader, "IHAVE <while-failed@example.net>", 436)
			sendNNTPCommand(t, conn, reader, "CHECK <while-failed@example.net>", 431)
			news, read := s.newsreader()
			defer news.Close()
			awaitReply(t, startPost(t, news, read, readerPostText("<post-while-failed@submit.example.net>", "", "refused")), "441")
			// Expiry does not write the article store.
			if out := controlTestCommand(t, s.binary, s.site, false, "storage", "expire"); !strings.Contains(out, reason) {
				t.Fatalf("storage expire while failed: %s", out)
			}

			// Readers and the delivery of queued articles keep working.
			browseLines(t, news, read, "ARTICLE "+warmUp, "220")
			s.control("peer", "resume", "down", "outbound")
			waitDelivered(t, s, warmUp)

			expectAdmission(t, s, "failed")
			expectLogged(t, s, failedLine, 1)

			s.restart()
			expectAdmission(t, s, "running")
			if line := s.admission(); line != "running" {
				t.Fatalf("admission after the restart: %s; want running without failed stores", line)
			}
			s.feed("after-restart", 1, 0, 0, "admitted again\r\n")
		})
	}
}

// Expiry writes the article store without an operator watching, so a
// permanent failure of its writes stops admission as a filing's does (P3
// of the durability review). A reader post whose ownership expires at once
// gives expiry a row to delete.
func TestFailedExpiryWriteStopsAdmissionUntilRestart(t *testing.T) {
	t.Parallel()
	for _, errno := range []string{"EIO", "EROFS"} {
		t.Run(errno, func(t *testing.T) {
			t.Parallel()
			s := newAdmissionSite(t)
			s.control("config", "set", "articles.owner-withdrawal-window", "1ns")
			news, read := s.newsreader()
			defer news.Close()
			const post = "<ownership-expires@submit.example.net>"
			awaitReply(t, startPost(t, news, read, readerPostText(post, "", "its ownership expires at once")), "240")

			setFaults(t, s.site, "write articles "+errno)
			out := controlTestCommand(t, s.binary, s.site, false, "storage", "expire")
			if !strings.Contains(out, "prune post ownership") || !strings.Contains(out, "injected "+errno) {
				t.Fatalf("storage expire with failing article writes: %s", out)
			}
			setFaults(t, s.site)
			expectAdmission(t, s, "failed", "reason: article store failed", "failed: articles (", "injected "+errno)
			failedLine := "ERROR admission state changed state=failed"
			lines := waitLogLines(t, s.log, failedLine)
			if len(lines) != 1 || !strings.Contains(lines[0], "store=articles") || !strings.Contains(lines[0], "injected "+errno) {
				t.Fatalf("want one error for the failed state, with the store and error, got:\n%s", strings.Join(s.log.lines(), "\n"))
			}

			// Offers are deferred, and expiry skips its writes.
			conn, reader := dialIHAVEPeer(t, s.binary, s.site)
			defer conn.Close()
			sendNNTPCommand(t, conn, reader, "IHAVE <after-expiry-failed@example.net>", 436)
			if out := controlTestCommand(t, s.binary, s.site, false, "storage", "expire"); !strings.Contains(out, "article store failed") {
				t.Fatalf("storage expire while failed: %s", out)
			}
			browseLines(t, news, read, "ARTICLE "+post, "220")
			expectLogged(t, s, failedLine, 1)

			s.restart()
			if line := s.admission(); line != "running" {
				t.Fatalf("admission after the restart: %s; want running without failed stores", line)
			}
			if out := s.control("storage", "expire"); !strings.HasPrefix(out, "cleared ") || !strings.Contains(out, "1 ownership records") {
				t.Fatalf("storage expire after the restart: %s", out)
			}
		})
	}
}

// changeUnsynced changes the store and waits until its sync has failed.
func changeUnsynced(store string) func(*testing.T, *syncRoundSite) {
	return func(t *testing.T, s *syncRoundSite) {
		t.Helper()
		s.change(t, store, "failing")
		waitLogLines(t, s.log, "ERROR sync failed store="+store)
	}
}

// addGroup adds a group, whose creation time the metadata write fault loses.
func addGroup(t *testing.T, s *syncRoundSite) {
	t.Helper()
	s.control("group", "add", "local.write-fails")
}

// offerDeferred offers an article that the write fault of the article store
// defers.
func offerDeferred(t *testing.T, s *syncRoundSite) {
	t.Helper()
	conn, reader := dialIHAVEPeer(t, s.binary, s.site)
	defer conn.Close()
	const id = "<write-fails@example.net>"
	offerArticle(t, conn, reader, id, ihaveArticle(id, "local.carried", time.Now(), "", "deferred\r\n"), 436)
}

func TestFailedCycbuffShowsButDoesNotStopAdmission(t *testing.T) {
	t.Parallel()
	s := newAdmissionSite(t)
	setFaults(t, s.site, "sync cycbuff:default fail")
	s.feed("failing", 1, 0, 0, "its sync fails\r\n")
	waitLogLines(t, s.log, "ERROR sync failed store=cycbuff:default")
	setFaults(t, s.site)
	waitUntil(t, "the failed cycbuff in the admission line", func() (bool, any) {
		line := s.admission()
		return strings.Contains(line, "cycbuff:default"), line
	})
	expectAdmission(t, s, "running", "failed: cycbuff:default (", "input/output error")

	// The buffer refuses appends, so a filing to it is deferred.
	conn, reader := dialIHAVEPeer(t, s.binary, s.site)
	defer conn.Close()
	const id = "<to-failed-buffer@example.net>"
	offerArticle(t, conn, reader, id, ihaveArticle(id, "local.carried", time.Now(), "", "deferred\r\n"), 436)
	expectRetrievable(t, s, warmUp)
	expectAdmission(t, s, "running", "cycbuff:default")
	expectLogged(t, s, "admission state changed", 0)
	expectLogged(t, s, "ERROR sync failed store=cycbuff:default", 1)

	s.restart()
	if line := s.admission(); line != "running" {
		t.Fatalf("admission after the restart: %s; want running without failed stores", line)
	}
	s.feed("after-restart", 1, 0, 0, "filed again\r\n")
}

func TestFailedQueueStopsQueuingForThatPeerUntilRestart(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, fault, text string
		// queued is whether the article that makes the fault take
		// effect is queued: a sync fails after the append.
		queued bool
	}{
		{"sync", "sync queue:down fail", "input/output error", true},
		{"write EIO", "write queue:down EIO", "injected EIO", false},
		{"write EROFS", "write queue:down EROFS", "injected EROFS", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newAdmissionSite(t)
			addQueueingPeer(t, s, "other")
			setFaults(t, s.site, c.fault)
			s.feed("failing", 1, 0, 0, "makes the queue fail\r\n")
			stopped := "ERROR outbound queue failed, queuing stopped until a restart peer=down"
			lines := waitLogLines(t, s.log, stopped)
			if len(lines) != 1 || !strings.Contains(lines[0], c.text) {
				t.Fatalf("want one error for the stopped queue, with its error, got:\n%s", strings.Join(s.log.lines(), "\n"))
			}
			waiting := 1
			if c.queued {
				waiting++
			}
			expectWaiting(t, s, waiting)

			// Articles are still accepted, but no longer queued for the
			// peer, also once the fault is lifted.
			s.feed("not-queued", 3, 0, 0, "accepted, not queued\r\n")
			setFaults(t, s.site)
			s.feed("still-not-queued", 2, 0, 0, "accepted, not queued\r\n")
			expectWaiting(t, s, waiting)
			expectAdmission(t, s, "running", "failed: queue:down (", c.text)
			if gauge := s.storeFailedGauge(); len(gauge) != 1 || gauge["queue:down"] != "1" {
				t.Fatalf("gonn_store_failed %v; want queue:down at 1 only", gauge)
			}
			// The five articles after the failure are counted as not
			// queued, and so is the one whose append failed.
			notQueued := "5"
			if !c.queued {
				notQueued = "6"
			}
			if line := statsLine(t, s.control("stats"), "outbound down not queued"); line != notQueued {
				t.Fatalf("outbound down not queued: %s; want %s", line, notQueued)
			}
			expectLogged(t, s, stopped, 1)
			if status := s.control("peer", "status", "other"); !strings.Contains(status, "outbound queue: 6 waiting") {
				t.Errorf("the other peer: %q; want all 6 articles in its queue", status)
			}
			expectLogged(t, s, "admission state changed", 0)
			expectRetrievable(t, s, warmUp)

			s.restart()
			if line := s.admission(); line != "running" {
				t.Fatalf("admission after the restart: %s; want running without failed stores", line)
			}
			if gauge := s.storeFailedGauge(); len(gauge) != 0 {
				t.Fatalf("gonn_store_failed after the restart: %v; want none", gauge)
			}
			s.feed("after-restart", 1, 0, 0, "queued again\r\n")
			expectWaiting(t, s, waiting+1)
		})
	}
}

// addQueueingPeer adds a peer whose outbound is paused, so it queues every
// article.
func addQueueingPeer(t *testing.T, s *syncRoundSite, name string) {
	t.Helper()
	password := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(password, []byte("fixture-outbound\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s.control("peer", "outbound", "set", name, "127.0.0.1:1", "remote-login", "--password-file", password)
	s.control("peer", "pause", name, "outbound")
	runSubscriptionCLI(t, s.binary, s.site, true, "limit", name, "*")
	runSubscriptionCLI(t, s.binary, s.site, true, "request", name, "*")
}

func TestQueueOutOfSpaceIsLoggedOnceWhileItLasts(t *testing.T) {
	t.Parallel()
	s := newAdmissionSite(t)
	waiting := 1
	for run, errno := range []string{"ENOSPC", "EDQUOT"} {
		setFaults(t, s.site, "write queue:down "+errno)
		s.feed("full-"+strings.ToLower(errno), 3, 0, 0, "accepted, not queued\r\n")
		expectWaiting(t, s, waiting)
		lines := waitLogged(t, s.log, "WARN append outbound queue after article acceptance peer=down", run+1)
		if len(lines) != run+1 || !strings.Contains(lines[run], "injected "+errno) {
			t.Fatalf("want one warning per run of failed appends, got:\n%s", strings.Join(s.log.lines(), "\n"))
		}
		expectAdmission(t, s, "running")
		if got, want := statsLine(t, s.control("stats"), "outbound down not queued"), strconv.Itoa(3*(run+1)); got != want {
			t.Errorf("outbound down not queued: %s; want %s", got, want)
		}
		if out := s.control("peer", "purge", "down"); !strings.Contains(out, strconv.Itoa(waiting)+" waiting") {
			t.Errorf("purge with a full disk: %q; want %d waiting", out, waiting)
		}
		waiting = 0
		expectWaiting(t, s, waiting)

		setFaults(t, s.site)
		s.feed("resumed-"+strings.ToLower(errno), 1, 0, 0, "queued again\r\n")
		waiting++
		expectWaiting(t, s, waiting)
		expectLogged(t, s, "INFO outbound queue appends resumed peer=down", run+1)
	}
	if line := s.admission(); line != "running" {
		t.Fatalf("admission: %s; want running without failed stores", line)
	}
}

// A command whose entry in the journal cannot be written shows that metadata.sqlite has
// failed, also if nothing else is written there. The command itself has done its work.
func TestAFailedJournalStopsAdmission(t *testing.T) {
	t.Parallel()
	s := newAdmissionSite(t)
	setFaults(t, s.site, "write metadata EIO")
	s.control("reload")
	if line := waitAdmission(t, s, "failed"); !strings.Contains(line, "metadata database failed") {
		t.Errorf("admission: %s", line)
	}
	if len(waitLogLines(t, s.log, "WARN write the journal of changes action=reload")) != 1 {
		t.Error("the log does not say that the entry is missing")
	}
}
