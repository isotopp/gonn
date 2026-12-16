package tests

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// The fault hooks of a gonnfaults build (T-04 of the durability epic) are
// driven through the file "gonnfaults" in the site directory, which the
// daemon rereads whenever it changes. These tests show that each kind of
// fault takes effect and clears. How gonn reacts to a fault is tested
// where that reaction is built, not here.

// faultsBinary is the gonn binary built with the gonnfaults tag. It is
// built once per test process, in a directory TestMain removes.
var faultsBinary struct {
	once sync.Once
	dir  string
	path string
	err  error
}

func buildFaultsTestBinary(t *testing.T) string {
	t.Helper()
	faultsBinary.once.Do(func() {
		faultsBinary.dir, faultsBinary.err = os.MkdirTemp("", "gonn-test-faults-binary-")
		if faultsBinary.err != nil {
			return
		}
		faultsBinary.path, faultsBinary.err = buildGonn(faultsBinary.dir, "gonnfaults")
	})
	if faultsBinary.err != nil {
		t.Fatalf("build gonn with gonnfaults: %v", faultsBinary.err)
	}
	return faultsBinary.path
}

// setFaults replaces the site's fault file with the given lines. It writes
// a new file and renames it into place, so the daemon never reads half a
// file and always sees a changed file.
func setFaults(t *testing.T, site string, lines ...string) {
	t.Helper()
	staged := filepath.Join(site, "gonnfaults.tmp")
	content := strings.Join(lines, "\n")
	if content != "" {
		content += "\n"
	}
	if err := os.WriteFile(staged, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(staged, filepath.Join(site, "gonnfaults")); err != nil {
		t.Fatal(err)
	}
}

// newFaultSite is a sync round site running the gonnfaults build, with its
// queue for the downstream open and every store synced.
func newFaultSite(t *testing.T) *syncRoundSite {
	t.Helper()
	setDaemonEnv(t, "GONN_SYNC_INTERVAL", "50ms")
	setDaemonEnv(t, "GONN_SYNC_BYTES", "1GiB")
	s := newSyncRoundSiteWith(t, buildFaultsTestBinary(t))
	if len(waitLogLines(t, s.log, "WARN fault hooks enabled")) != 1 {
		t.Fatalf("the gonnfaults build did not log its hooks:\n%s", strings.Join(s.log.lines(), "\n"))
	}
	s.feed("warm-up", 1, 0, 0, "opens the queue\r\n")
	s.waitRounds(2)
	return s
}

// syncsOf returns the sync count of the named store in counts.
func syncsOf(c syncCounts, store string) int {
	switch store {
	case "cycbuff:default":
		return c.cycbuff
	case "articles":
		return c.articles
	case "metadata":
		return c.metadata
	case "queue:down":
		return c.queue
	}
	panic("unknown store " + store)
}

// faultStores are the stores of the sync round site, one of each kind.
var faultStores = []string{"cycbuff:default", "articles", "metadata", "queue:down"}

// change makes a change that the store has to sync: a group for the metadata
// database, and an article for the others. The returned function waits until
// gonn has accepted it: an article can wait for a sync of the article store
// that is running.
func (s *syncRoundSite) change(t *testing.T, store, name string) (accepted func()) {
	t.Helper()
	if store == "metadata" {
		s.control("group", "add", "local."+name)
		return func() {}
	}
	conn, reader := dialIHAVEPeer(t, s.binary, s.site)
	id := "<" + name + "@example.net>"
	sendNNTPCommand(t, conn, reader, "IHAVE "+id, 335)
	writeArticle(t, conn, ihaveArticle(id, "local.carried", time.Now(), "", "changes the stores\r\n"))
	return func() {
		t.Helper()
		defer conn.Close()
		expectNNTPResponse(t, reader, 235)
	}
}

func TestFaultHoldsAStoreSync(t *testing.T) {
	t.Parallel()
	for _, store := range faultStores {
		t.Run(store, func(t *testing.T) {
			t.Parallel()
			s := newFaultSite(t)
			setFaults(t, s.site, "sync "+store+" hold")
			accepted := s.change(t, store, "held")
			// The next round finds the store changed and stops in its sync.
			waitLogLines(t, s.log, "INFO sync held")
			held := s.counts()
			// Nothing marks a round that does not happen: wait for ten
			// intervals of 50 ms and see that none finished.
			time.Sleep(daemonWait(500 * time.Millisecond))
			still := s.counts().minus(held)
			if still.rounds != 0 || syncsOf(still, store) != 0 {
				t.Fatalf("rounds went on while the sync of %s was held: %+v", store, still)
			}

			setFaults(t, s.site)
			accepted()
			released := s.waitRounds(2).minus(held)
			if syncsOf(released, store) == 0 {
				t.Fatalf("%s was not synced once the hold was lifted: %+v", store, released)
			}
			if n := s.log.count("sync failed"); n != 0 {
				t.Fatalf("a held sync failed:\n%s", strings.Join(s.log.lines(), "\n"))
			}
		})
	}
}

func TestFaultFailsAStoreSync(t *testing.T) {
	t.Parallel()
	for _, store := range faultStores {
		t.Run(store, func(t *testing.T) {
			t.Parallel()
			s := newFaultSite(t)
			failed := "ERROR sync failed store=" + store

			// The stores keep a failed sync for good, so the fault is first
			// set and lifted while nothing needs a sync: the write after it
			// syncs.
			setFaults(t, s.site, "sync "+store+" fail")
			before := s.waitRounds(3)
			setFaults(t, s.site)
			s.change(t, store, "after-lifted")()
			if got := s.waitRounds(2).minus(before); syncsOf(got, store) == 0 {
				t.Fatalf("%s was not synced after the fault was lifted: %+v", store, got)
			}
			if n := s.log.count(failed); n != 0 {
				t.Fatalf("%s failed while the fault was set but nothing to sync, or after it was lifted:\n%s", store, strings.Join(s.log.lines(), "\n"))
			}

			setFaults(t, s.site, "sync "+store+" fail")
			s.change(t, store, "failing")
			lines := waitLogLines(t, s.log, failed)
			s.waitRounds(2)
			lines = matchingLines(s.log, failed)
			if len(lines) != 1 || !strings.Contains(lines[0], "input/output error") {
				t.Fatalf("want one failed sync of %s with an I/O error, got:\n%s", store, strings.Join(s.log.lines(), "\n"))
			}
		})
	}
}

// writeErrors are the temporary errors a write fault can inject, with the
// text the injected error carries. The store recovers from them once the
// fault is lifted. EIO and EROFS fail a store until a restart
// (admission_state_test.go shows them).
var writeErrors = []struct{ name, text string }{
	{"ENOSPC", "database or disk is full (13)"},
	{"EDQUOT", "disk I/O error (778)"},
}

// Articles are still filed then, since only the control messages and the
// groups' creation times are in the metadata database.
func TestFaultFailsMetadataWrites(t *testing.T) {
	t.Parallel()
	s := newFaultSite(t)
	const failed = "WARN record group creation times"
	for run, e := range writeErrors {
		setFaults(t, s.site, "write metadata "+e.name)
		s.control("group", "add", "local.failing-"+strings.ToLower(e.name))
		lines := waitLogged(t, s.log, failed, run+1)
		if len(lines) != run+1 || !strings.Contains(lines[run], e.text) || !strings.Contains(lines[run], "injected "+e.name) {
			t.Fatalf("%s: want one failed write carrying the injected error, got:\n%s", e.name, strings.Join(s.log.lines(), "\n"))
		}
		s.feed("filed-"+strings.ToLower(e.name), 1, 0, 0, "filed all the same\r\n")

		setFaults(t, s.site)
		s.control("group", "add", "local.recorded-"+strings.ToLower(e.name))
		expectLogged(t, s, failed, run+1)
	}
}

// A write of the article store that finds the disk full is repeated until
// there is space, and so the filing waits. Without free space, articles are
// deferred before they are written.
func TestFaultFillsTheArticleStore(t *testing.T) {
	t.Parallel()
	setDaemonEnv(t, "GONN_MIN_FREE", "0")
	s := newFaultSite(t)
	conn, reader := dialIHAVEPeer(t, s.binary, s.site)
	defer conn.Close()

	setFaults(t, s.site, "space articles 0")
	offerUntil(t, conn, reader, "full", 436)
	const id = "<held@example.net>"
	raw := ihaveArticle(id, "local.carried", time.Now(), "", "filed once there is space\r\n")
	offerArticle(t, conn, reader, id, raw, 436)
	if lines := waitLogLines(t, s.log, "article transfer deferred message-id="+id); !strings.Contains(lines[0], "no space left on device") {
		t.Fatalf("want a deferral for lack of space, got:\n%s", strings.Join(s.log.lines(), "\n"))
	}
	setFaults(t, s.site)
	offerUntil(t, conn, reader, "space-again", 235)

	setFaults(t, s.site, "write articles ENOSPC")
	sendNNTPCommand(t, conn, reader, "IHAVE "+id, 335)
	writeArticle(t, conn, raw)
	reply := make(chan string, 1)
	go func() {
		line, _ := reader.ReadString('\n')
		reply <- line
	}()
	expectNoReply(t, reply, daemonWait(300*time.Millisecond))
	setFaults(t, s.site)
	awaitReply(t, reply, "235")
	if n := s.log.count("sync failed"); n != 0 {
		t.Fatalf("a full disk failed a sync for good:\n%s", strings.Join(s.log.lines(), "\n"))
	}
}

func TestFaultFailsQueueWrites(t *testing.T) {
	t.Parallel()
	s := newFaultSite(t)
	conn, reader := dialIHAVEPeer(t, s.binary, s.site)
	defer conn.Close()
	waiting := 1 // The warm-up article.
	for _, e := range writeErrors {
		id := fmt.Sprintf("<queue-%s@example.net>", strings.ToLower(e.name))
		setFaults(t, s.site, "write queue:down "+e.name)
		offerArticle(t, conn, reader, id, ihaveArticle(id, "local.carried", time.Now(), "", "not queued\r\n"), 235)
		lines := waitLogLines(t, s.log, "append outbound queue after article acceptance peer=down message-id="+id)
		if len(lines) != 1 || !strings.Contains(lines[0], e.text) || !strings.Contains(lines[0], "injected "+e.name) {
			t.Fatalf("%s: want one failed append carrying the injected error, got:\n%s", e.name, strings.Join(s.log.lines(), "\n"))
		}
		expectWaiting(t, s, waiting)

		setFaults(t, s.site)
		id = fmt.Sprintf("<queued-%s@example.net>", strings.ToLower(e.name))
		offerArticle(t, conn, reader, id, ihaveArticle(id, "local.carried", time.Now(), "", "queued\r\n"), 235)
		waiting++
		expectWaiting(t, s, waiting)
	}
}

func TestNormalBuildIgnoresTheFaultFile(t *testing.T) {
	t.Parallel()
	setDaemonEnv(t, "GONN_SYNC_INTERVAL", "50ms")
	setDaemonEnv(t, "GONN_SYNC_BYTES", "1GiB")
	s := newSyncRoundSite(t)
	setFaults(t, s.site,
		"sync cycbuff:default fail",
		"sync articles fail",
		"sync metadata fail",
		"sync queue:down fail",
		"write articles EIO",
		"write metadata ENOSPC",
		"write queue:down EIO",
		"space articles 0",
		"space metadata 0",
	)
	before := s.counts()
	s.control("group", "add", "local.ignored")
	s.feed("ignored", 5, 0, 0, "the normal build has no fault hooks\r\n")
	got := s.waitRounds(2).minus(before)
	for _, store := range faultStores {
		if syncsOf(got, store) == 0 {
			t.Errorf("%s was not synced: %+v", store, got)
		}
	}
	expectWaiting(t, s, 5)
	for _, message := range []string{"fault hooks enabled", "sync failed", "deferred", "append outbound queue"} {
		if s.log.count(message) != 0 {
			t.Fatalf("the normal build logged %q:\n%s", message, strings.Join(s.log.lines(), "\n"))
		}
	}
}

// matchingLines returns the logged lines that contain message.
func matchingLines(l *daemonLog, message string) []string {
	var lines []string
	for _, line := range l.lines() {
		if strings.Contains(line, message) {
			lines = append(lines, line)
		}
	}
	return lines
}

// waitLogLines waits until a logged line contains message, and returns the
// lines that do.
func waitLogLines(t *testing.T, l *daemonLog, message string) []string {
	t.Helper()
	return waitLogged(t, l, message, 1)
}

// waitLogged waits until at least n logged lines contain message, and
// returns the lines that do. The log reaches the test through a pipe, so
// a line can arrive after the reply to the request that caused it.
func waitLogged(t *testing.T, l *daemonLog, message string, n int) []string {
	t.Helper()
	var lines []string
	waitUntil(t, fmt.Sprintf("%d logged lines with %q", n, message), func() (bool, any) {
		lines = matchingLines(l, message)
		return len(lines) >= n, fmt.Sprintf("%d lines in\n%s", len(lines), strings.Join(l.lines(), "\n"))
	})
	return lines
}

// expectWaiting checks the downstream's queue length in gonn peer status.
func expectWaiting(t *testing.T, s *syncRoundSite, n int) {
	t.Helper()
	status := s.control("peer", "status", "down")
	if !strings.Contains(status, fmt.Sprintf("outbound queue: %d waiting", n)) {
		t.Fatalf("downstream status %q; want %d waiting", status, n)
	}
}
