package tests

import (
	"bufio"
	"fmt"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A reader post is on disk before gonn answers 240 (US-02 of the
// durability epic): after filing it, the post path waits for a sync round
// that started after the post was committed and queued. These tests use
// the sync round site with an hour's interval, so only the posts start
// rounds.

// newPostSyncSite is the sync round site with an hour's interval and
// sync bytes that are never reached, running the given binary.
func newPostSyncSite(t *testing.T, binary string) *syncRoundSite {
	t.Helper()
	setDaemonEnv(t, "GONN_SYNC_INTERVAL", "1h")
	setDaemonEnv(t, "GONN_SYNC_BYTES", "1GiB")
	return newSyncRoundSiteWith(t, binary)
}

// newPostFaultSite is newPostSyncSite with the gonnfaults build.
func newPostFaultSite(t *testing.T) *syncRoundSite {
	t.Helper()
	s := newPostSyncSite(t, buildFaultsTestBinary(t))
	if len(waitLogLines(t, s.log, "WARN fault hooks enabled")) != 1 {
		t.Fatalf("the gonnfaults build did not log its hooks:\n%s", strings.Join(s.log.lines(), "\n"))
	}
	// Lift any fault before the daemon stops, so that a test that fails
	// while a sync is held does not hold the final round too.
	t.Cleanup(func() { setFaults(t, s.site) })
	return s
}

// readerPostText is a reader post to local.carried with extra header
// fields.
func readerPostText(id, fields, body string) string {
	return "From: reader@example.net\r\nSubject: Reader post\r\nMessage-ID: " + id +
		"\r\nNewsgroups: local.carried\r\n" + fields + "\r\n" + body + "\r\n"
}

// startPost sends POST and the article, and returns a channel that gets
// the reply line, or the read error, once gonn answers.
func startPost(t *testing.T, conn net.Conn, read *bufio.Reader, raw string) <-chan string {
	t.Helper()
	browseResponse(t, conn, read, "POST", "340")
	var wire strings.Builder
	for line := range strings.SplitAfterSeq(raw, "\r\n") {
		if strings.HasPrefix(line, ".") {
			wire.WriteByte('.')
		}
		wire.WriteString(line)
	}
	wire.WriteString(".\r\n")
	if err := conn.SetDeadline(time.Now().Add(daemonGuard())); err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprint(conn, wire.String()); err != nil {
		t.Fatal(err)
	}
	reply := make(chan string, 1)
	go func() {
		line, err := read.ReadString('\n')
		if err != nil {
			line = "read error: " + err.Error()
		}
		reply <- line
	}()
	return reply
}

// awaitReply waits for a post's reply and checks its code.
func awaitReply(t *testing.T, reply <-chan string, code string) string {
	t.Helper()
	select {
	case line := <-reply:
		if !strings.HasPrefix(line, code+" ") {
			t.Fatalf("post reply %q; want %s", line, code)
		}
		return line
	case <-time.After(daemonGuard()):
		t.Fatalf("no reply to the post; want %s", code)
		return ""
	}
}

// expectNoReply checks that a post is not answered for a while. Nothing
// marks a reply that does not come, so the callers watch for half a
// second, stretched for a race-built daemon.
func expectNoReply(t *testing.T, reply <-chan string, wait time.Duration) {
	t.Helper()
	select {
	case line := <-reply:
		t.Fatalf("post answered %q while its sync round was held", line)
	case <-time.After(wait):
	}
}

// waitFiled waits until the article is filed, as STAT on conn shows.
func waitFiled(t *testing.T, conn net.Conn, read *bufio.Reader, id string) {
	t.Helper()
	waitUntil(t, id+" filed", func() (bool, any) {
		if _, err := fmt.Fprintf(conn, "STAT %s\r\n", id); err != nil {
			t.Fatal(err)
		}
		line, err := read.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		return strings.HasPrefix(line, "223 "), "STAT: " + line
	})
}

func TestReaderPostIsAnsweredAfterASyncRound(t *testing.T) {
	t.Parallel()
	s := newPostSyncSite(t, buildControlTestBinary(t))
	conn, read := s.newsreader()
	defer conn.Close()
	before := s.counts()
	if before.rounds != 0 {
		t.Fatalf("rounds ran with an hour's interval before the post: %+v", before)
	}
	if stats := s.control("stats"); statsLine(t, stats, "reader post p50") != "none" {
		t.Fatalf("a post was timed before any post:\n%s", stats)
	}

	const id = "<synced-post@submit.example.net>"
	started := time.Now()
	// Any reply short of the hour shows that the post started its own
	// round, so awaitReply's guard is the bound; a busy machine can stall
	// a sync for seconds.
	awaitReply(t, startPost(t, conn, read, readerPostText(id, "", "on disk before 240")), "240")
	took := time.Since(started)
	got := s.counts().minus(before)
	t.Logf("post answered in %s: %+v", took.Round(time.Millisecond), got)
	if got.rounds < 1 || got.cycbuff < 1 || got.articles < 1 || got.queue < 1 {
		t.Errorf("no round synced the cycbuff, articles and queue before the 240: %+v", got)
	}
	stats := s.control("stats")
	for _, line := range []string{"reader post p50", "reader post p99"} {
		if statsLine(t, stats, line) == "none" {
			t.Errorf("%s: none after a post:\n%s", line, stats)
		}
	}
	browseResponse(t, conn, read, "STAT "+id, "223")
}

func TestReaderPostWaitsForAHeldSync(t *testing.T) {
	t.Parallel()
	s := newPostFaultSite(t)
	conn, read := s.newsreader()
	defer conn.Close()
	other, otherRead := s.newsreader()
	defer other.Close()

	const id = "<held-post@submit.example.net>"
	setFaults(t, s.site, "sync articles hold")
	reply := startPost(t, conn, read, readerPostText(id, "", "waits for its round"))
	waitFiled(t, other, otherRead, id)
	expectNoReply(t, reply, daemonWait(500*time.Millisecond))
	if got := s.counts(); got.rounds != 0 {
		t.Fatalf("a round finished while the articles sync was held: %+v", got)
	}

	setFaults(t, s.site)
	awaitReply(t, reply, "240")
	if got := s.counts(); got.rounds < 1 || got.articles < 1 {
		t.Errorf("the post was answered before a round synced articles: %+v", got)
	}
}

func TestReaderPostFailsWhenTheSyncFails(t *testing.T) {
	t.Parallel()
	s := newPostFaultSite(t)
	conn, read := s.newsreader()
	defer conn.Close()

	const id = "<failed-sync@submit.example.net>"
	setFaults(t, s.site, "sync articles fail")
	line := awaitReply(t, startPost(t, conn, read, readerPostText(id, "", "not confirmed")), "441")
	if !strings.Contains(line, "temporarily") {
		t.Errorf("reply %q; want a temporary failure", line)
	}
	if lines := waitLogLines(t, s.log, "ERROR sync failed store=articles"); len(lines) != 1 {
		t.Errorf("want one failed articles sync in the log, got:\n%s", strings.Join(s.log.lines(), "\n"))
	}
	// The post stays filed, and may still become durable in a later round.
	browseResponse(t, conn, read, "STAT "+id, "223")

	// The article store keeps its failed sync until a restart, so posts are
	// not confirmed even once the fault is lifted.
	setFaults(t, s.site)
	awaitReply(t, startPost(t, conn, read, readerPostText("<after-failure@submit.example.net>", "", "still not confirmed")), "441")
}

// A failed queue stops queuing for its peer, but the post itself is
// durable without its delivery entries (US-04 and US-06 of the durability
// epic), so the round's queue error is not the post's.
func TestReaderPostIsConfirmedAfterAFailedQueueSync(t *testing.T) {
	t.Parallel()
	s := newPostFaultSite(t)
	conn, read := s.newsreader()
	defer conn.Close()

	setFaults(t, s.site, "sync queue:down fail")
	const first = "<queue-sync-fails@submit.example.net>"
	awaitReply(t, startPost(t, conn, read, readerPostText(first, "", "its queue sync fails")), "240")
	stopped := "ERROR outbound queue failed, queuing stopped until a restart peer=down"
	waitLogLines(t, s.log, stopped)

	// The queue keeps its failed sync until a restart, and every round
	// returns it; later posts are confirmed all the same.
	setFaults(t, s.site)
	const later = "<after-queue-failure@submit.example.net>"
	before := s.counts()
	awaitReply(t, startPost(t, conn, read, readerPostText(later, "", "confirmed")), "240")
	if got := s.counts().minus(before); got.rounds < 1 || got.cycbuff < 1 || got.articles < 1 {
		t.Errorf("the post was answered before a round synced the cycbuff and articles: %+v", got)
	}
	for _, id := range []string{first, later} {
		browseLines(t, conn, read, "ARTICLE "+id, "220")
	}
	expectLogged(t, s, stopped, 1)
	expectLogged(t, s, "WARN local post not synced", 0)
}

func TestConcurrentReaderPostsShareRounds(t *testing.T) {
	t.Parallel()
	const posts = 8
	s := newPostFaultSite(t)
	watch, watchRead := s.newsreader()
	defer watch.Close()
	type poster struct {
		conn net.Conn
		read *bufio.Reader
	}
	var posters []poster
	for range posts {
		conn, read := s.newsreader()
		defer conn.Close()
		posters = append(posters, poster{conn, read})
	}
	id := func(i int) string { return fmt.Sprintf("<shared-%d@submit.example.net>", i) }

	// The first post starts a round, which is held in the sync of the queue.
	// The others are filed while it is held, so they all wait for the
	// next round. A held sync of the article store would not do: it writes
	// nothing while it syncs its log, so the others would not be filed.
	setFaults(t, s.site, "sync queue:down hold")
	var replies []<-chan string
	replies = append(replies, startPost(t, posters[0].conn, posters[0].read, readerPostText(id(0), "", "first")))
	waitFiled(t, watch, watchRead, id(0))
	// The round has synced the article store once it reached the held sync.
	waitUntil(t, "the first post's round to reach the held sync", func() (bool, any) {
		got := s.counts()
		return got.articles > 0, got
	})
	for i := 1; i < posts; i++ {
		replies = append(replies, startPost(t, posters[i].conn, posters[i].read, readerPostText(id(i), "", "shares a round")))
	}
	for i := 1; i < posts; i++ {
		waitFiled(t, watch, watchRead, id(i))
	}
	for _, reply := range replies {
		expectNoReply(t, reply, 0)
	}
	// The last posts queue their deliveries and then wait for the next
	// round, which has not started while the first is held.
	waitStatsLine(t, s.binary, s.site, "sync round waiting", strconv.Itoa(posts-1))

	setFaults(t, s.site)
	for _, reply := range replies {
		awaitReply(t, reply, "240")
	}
	got := s.counts()
	t.Logf("%d posts: %+v", posts, got)
	if got.rounds > 2 {
		t.Errorf("%d posts took %d rounds; want the held round and one shared round", posts, got.rounds)
	}
}

func TestReaderCancelWaitsForASyncRound(t *testing.T) {
	t.Parallel()
	s := newPostFaultSite(t)
	// The test waits until it can see the cancel.
	s.control("reader", "groups", "reader-fixture", "local.carried,control.cancel")
	conn, read := s.newsreader()
	defer conn.Close()
	other, otherRead := s.newsreader()
	defer other.Close()

	const target = "<cancel-target@submit.example.net>"
	const cancel = "<cancel-control@submit.example.net>"
	awaitReply(t, startPost(t, conn, read, readerPostText(target, "", "to be cancelled")), "240")
	before := s.counts()

	setFaults(t, s.site, "sync articles hold")
	reply := startPost(t, conn, read, readerPostText(cancel, "Control: cancel "+target+"\r\n", "cancel"))
	waitFiled(t, other, otherRead, cancel)
	expectNoReply(t, reply, daemonWait(500*time.Millisecond))
	if got := s.counts().minus(before); got.rounds != 0 {
		t.Fatalf("a round finished while the articles sync was held: %+v", got)
	}

	setFaults(t, s.site)
	awaitReply(t, reply, "240")
	if got := s.counts().minus(before); got.rounds < 1 || got.articles < 1 {
		t.Errorf("the cancel was answered before a round synced articles: %+v", got)
	}
	browseResponse(t, conn, read, "STAT "+target, "430")
}
