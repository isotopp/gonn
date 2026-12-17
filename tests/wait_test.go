package tests

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gonn/internal/peerqueue"
)

// Every deadline, timeout and wait on a test daemon goes through daemonWait,
// so it stretches when the daemon is race-built. Two kinds of duration go
// through it:
//
//   - A guard against a hang costs nothing when the test passes, so it is
//     generous: daemonGuard, or a multiple of it for a wait that spans
//     many daemon operations.
//   - A duration the test asserts on, or waits out to see that nothing
//     happens, is as short as the behaviour allows; its call site says why.

// hangGuard is how long a wait on the daemon may take before the test calls
// it a hang. A passing test never waits this long; on a busy machine a
// single fsync has taken seconds, so the guard leaves room for several.
const hangGuard = 30 * time.Second

// pollInterval is how often waitUntil looks again.
const pollInterval = 10 * time.Millisecond

// daemonWait stretches a wait on a test daemon when it is race-built, since
// the race detector slows it several times over.
func daemonWait(d time.Duration) time.Duration {
	if os.Getenv("GONN_TEST_DAEMON_RACE") == "1" {
		return 6 * d
	}
	return d
}

// daemonGuard bounds a wait that only guards against a hang.
func daemonGuard() time.Duration { return daemonWait(hangGuard) }

// waitUntil calls check until it reports done, and fails the test with
// what check last observed if daemonGuard passes first. It stops early,
// without a message of its own, when another goroutine has failed the test.
func waitUntil(t testing.TB, what string, check func() (done bool, observed any)) {
	t.Helper()
	waitUntilWithin(t, daemonGuard(), what, check)
}

// waitUntilWithin is waitUntil with its own deadline, for a wait the test
// bounds more tightly than a hang.
func waitUntilWithin(t testing.TB, wait time.Duration, what string, check func() (done bool, observed any)) {
	t.Helper()
	deadline := time.Now().Add(wait)
	for {
		done, observed := check()
		if done {
			return
		}
		if t.Failed() {
			t.FailNow()
		}
		if time.Now().After(deadline) {
			t.Fatalf("waited %s for %s; last observed: %+v", wait, what, observed)
		}
		time.Sleep(pollInterval)
	}
}

// waitForGoroutine waits until a goroutine of the test process is blocked
// in the wait state (as the runtime names it in a stack dump, such as
// "sync.RWMutex.Lock"; empty for any state) with every frame in its stack.
// In-process tests use it to see that a filing or a storage change has
// reached a lock, where the daemon has nothing else to observe.
func waitForGoroutine(t testing.TB, state string, frames ...string) {
	t.Helper()
	waitUntil(t, "a goroutine in "+strings.Join(frames, " under ")+" ["+state+"]", func() (bool, any) {
		buf := make([]byte, 1<<20)
		for {
			n := runtime.Stack(buf, true)
			if n < len(buf) {
				buf = buf[:n]
				break
			}
			buf = make([]byte, 2*len(buf))
		}
		for g := range strings.SplitSeq(string(buf), "\n\n") {
			header, _, _ := strings.Cut(g, "\n")
			if state != "" && !strings.Contains(header, "["+state) {
				continue
			}
			found := true
			for _, frame := range frames {
				if !strings.Contains(g, frame) {
					found = false
					break
				}
			}
			if found {
				return true, nil
			}
		}
		return false, "no such goroutine"
	})
}

// peerQueuePath is the directory of a peer's outbound queue in a site whose
// storage directory is in its default place.
func peerQueuePath(site, peer string) string {
	return filepath.Join(site, "storage", "queues", peer)
}

// queueEntries returns the entries of the queue at path, in the order in which
// gonn offers them. A running daemon may have settled some of them since its last
// sync round.
func queueEntries(t testing.TB, path string) []peerqueue.Entry {
	t.Helper()
	entries, err := peerqueue.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

// queuedIDs returns the Message-IDs of queueEntries.
func queuedIDs(t testing.TB, path string) []string {
	t.Helper()
	var ids []string
	for _, entry := range queueEntries(t, path) {
		ids = append(ids, entry.MessageID)
	}
	return ids
}

// appendToQueue adds entries to the queue at path, which no daemon may have open.
// It makes a queue that does not exist.
func appendToQueue(t testing.TB, path string, entries ...peerqueue.Entry) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	queue, err := peerqueue.Open(path, peerqueue.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if err := queue.Append(entry); err != nil {
			t.Fatal(err)
		}
	}
	if err := queue.Close(); err != nil {
		t.Fatal(err)
	}
}
