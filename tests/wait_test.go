package tests

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gonn/internal/queue"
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

// sqliteBusy is SQLite's primary result code for a database locked by
// another connection.
const sqliteBusy = 5

// retryBusy calls f until it returns an error other than SQLITE_BUSY, and
// returns that error, or nil. A test that opens or writes a database of a
// running daemon competes with the daemon's own connections, whose syncs
// can hold a lock longer than the store's busy timeout on a busy machine.
func retryBusy(t testing.TB, what string, f func() error) error {
	t.Helper()
	var err error
	waitUntil(t, what+" without SQLITE_BUSY", func() (bool, any) {
		err = f()
		var coded interface{ Code() int }
		return !errors.As(err, &coded) || coded.Code()&0xff != sqliteBusy, err
	})
	return err
}

// peerQueuePath is the file of a peer's outbound queue in a site whose storage
// directory is in its default place.
func peerQueuePath(site, peer string) string {
	return filepath.Join(site, "storage", "queues", peer+".sqlite")
}

// openDaemonQueue opens the outbound queue at path, which a running daemon
// may hold open. It makes one that the daemon has not made yet, and its
// directory. The caller closes it.
func openDaemonQueue(t testing.TB, path string) *queue.Store {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	var store *queue.Store
	err := retryBusy(t, "open "+path, func() error {
		var err error
		store, err = queue.Open(t.Context(), path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return store
}
