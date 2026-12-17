package tests

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
)

// A peer queue that fails does not refuse the article: it is accepted,
// filed and readable, and the failure is logged (US-05 of the test review).
// admission_state_test.go shows the queue whose sync or write fails
// (TestFailedQueueStopsQueuingForThatPeerUntilRestart, also its
// gonn_store_failed series, and TestQueueOutOfSpaceIsLoggedOnceWhileItLasts),
// and TestRetainedArrivalsQueueMatchingDownstreams a queue that cannot be
// created, which the other peers' queues do not notice. Damage in the file of a
// queue is no failure: what cannot be read is lost, and queuing goes on.

func TestDamagedQueueGoesOn(t *testing.T) {
	t.Parallel()
	setDaemonEnv(t, "GONN_SYNC_INTERVAL", "50ms")
	setDaemonEnv(t, "GONN_SYNC_BYTES", "1GiB")
	s := newSyncRoundSite(t)
	s.feed("warm-up", 3, 0, 0, "one of them will be damaged\r\n")
	s.stop()
	segments := dataBelow(t, peerQueuePath(s.site, "down"))
	if len(segments) != 1 {
		t.Fatalf("segments %v; want one", segments)
	}
	overwrite(t, segments[0], 0, []byte("garbage!"))

	s.start()
	s.feed("queued", 3, 0, 0, "accepted and queued\r\n")
	expectWaiting(t, s, 5)
	if line := s.admission(); line != "running" {
		t.Errorf("admission: %s; want running without failed stores", line)
	}
	lines := waitLogLines(t, s.log, "WARN outbound queue has lines that cannot be read")
	if len(lines) != 1 || !strings.Contains(lines[0], segments[0]) {
		t.Errorf("want one warning that names the file, got:\n%s", strings.Join(lines, "\n"))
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
