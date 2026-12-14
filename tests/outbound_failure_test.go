package tests

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A peer queue that fails does not refuse the article: it is accepted,
// filed and readable, and the failure is logged (US-05 of the test review).
// admission_state_test.go shows the queue whose sync or write fails
// (TestFailedQueueStopsQueuingForThatPeerUntilRestart, also its
// gonn_store_failed series, and TestQueueOutOfSpaceIsLoggedOnceWhileItLasts),
// and TestRetainedArrivalsQueueMatchingDownstreams a queue that cannot be
// created, which the other peers' queues do not notice. Here the queue
// database is corrupt when the daemon starts: the first article for the
// peer finds it, and the queue fails as one whose write fails does.

func TestCorruptQueueDatabaseLeavesArticlesAccepted(t *testing.T) {
	t.Parallel()
	setDaemonEnv(t, "GONN_SYNC_INTERVAL", "50ms")
	setDaemonEnv(t, "GONN_SYNC_BYTES", "1GiB")
	s := newSyncRoundSite(t)
	s.feed("warm-up", 1, 0, 0, "opens the queue\r\n")
	s.stop()
	path := filepath.Join(s.site, "peers", "down", "outbound.sqlite")
	overwrite(t, path, 0, bytes.Repeat([]byte("garbage!"), 16))
	corrupt, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	// The queue opens with the first article for the peer, not at the
	// start, so the daemon starts.
	s.start()
	reason := fmt.Sprintf("open outbound queue %q: file is not a database (26)", path)
	if waiting := statsLine(t, s.control("stats"), "outbound down waiting"); waiting != "unknown ("+reason+")" {
		t.Fatalf("outbound down waiting: %s; want unknown with the reason", waiting)
	}
	ids := s.feed("not-queued", 3, 0, 0, "accepted without a queue\r\n")
	stopped := "ERROR outbound queue failed, queuing stopped until a restart peer=down"
	lines := waitLogLines(t, s.log, stopped)
	if len(lines) != 1 || !strings.Contains(lines[0], "file is not a database") {
		t.Fatalf("want one error for the failed queue, with its reason, got:\n%s", strings.Join(s.log.lines(), "\n"))
	}
	for _, id := range ids {
		expectRetrievable(t, s, id)
	}
	stats := s.control("stats")
	if line := statsLine(t, stats, "admission"); !strings.HasPrefix(line, "running; failed: queue:down (") || !strings.Contains(line, "file is not a database") {
		t.Fatalf("admission: %s; want running with queue:down failed", line)
	}
	if line := statsLine(t, stats, "outbound down not queued"); line != "3" {
		t.Fatalf("outbound down not queued: %s; want 3", line)
	}
	expectLogged(t, s, "WARN open outbound queue after article acceptance", 0)
	s.stop()
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, corrupt) {
		t.Fatalf("the corrupt queue database changed: %v", err)
	}
}

// The articles a full disk kept out of a peer's queue are counted, though
// the failure is logged only once while it lasts.
func TestArticlesNotQueuedForAPeerAreCounted(t *testing.T) {
	t.Parallel()
	s := newAdmissionSite(t)
	setFaults(t, s.site, "write queue:down ENOSPC")
	s.feed("not-queued", 3, 0, 0, "accepted, not queued\r\n")
	setFaults(t, s.site)
	address := transitTestAddress(t, s.control("stats"), "metrics HTTP")
	waitUntil(t, "three articles counted as not queued for down", func() (bool, any) {
		metrics := httpGet(t, "http://"+address+"/metrics")
		return strings.Contains(metrics, `gonn_outbound_not_queued_total{peer="down"} 3`+"\n"), metrics
	})
}

// httpGet returns the body of a GET of url.
func httpGet(t *testing.T, url string) string {
	t.Helper()
	client := &http.Client{Timeout: daemonGuard()}
	resp, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body bytes.Buffer
	if _, err := body.ReadFrom(resp.Body); err != nil {
		t.Fatal(err)
	}
	return body.String()
}
