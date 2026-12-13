package tests

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The daemon runs one sync round over the cycbuffs, the metadata database
// and the peer queues (ADR 0001 of the durability epic). These tests read
// the round and per-store sync counts from gonn stats on a site with one
// cycbuff ("default"), the metadata database, and one paused downstream
// ("down") whose queue takes every article.

// syncRoundSite is a running daemon set up for the sync round tests.
type syncRoundSite struct {
	t       *testing.T
	binary  string
	site    string
	process *os.Process
	stopped <-chan error
	log     *daemonLog
	// downstream is the paused downstream "down".
	downstream downstreamFixture
}

// newSyncRoundSite builds a site with an inbound peer, a paused downstream
// subscribed to everything, and a reader account, and starts it. The
// caller sets GONN_SYNC_INTERVAL and GONN_SYNC_BYTES first.
func newSyncRoundSite(t *testing.T) *syncRoundSite {
	t.Helper()
	return newSyncRoundSiteWith(t, buildControlTestBinary(t))
}

// newSyncRoundSiteWith is newSyncRoundSite with the given gonn binary.
func newSyncRoundSiteWith(t *testing.T, binary string) *syncRoundSite {
	t.Helper()
	s := &syncRoundSite{t: t, binary: binary, site: shortControlTestDir(t)}
	initControlTestSite(t, s.binary, s.site)
	fixture := newDownstreamFixture(t, false, nil)
	s.downstream = fixture
	s.start()
	t.Cleanup(s.stop)
	configureIHAVEPeer(t, s.binary, s.site)
	s.control("operator", "config", "set", "path-identity", "submit.example.net")
	s.control("operator", "group", "add", "local.carried")
	s.control("operator", "config", "set", "reader.implicit-tls", "127.0.0.1:0")
	s.control("operator", "config", "set", "reader.enabled", "true")
	password := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(password, []byte("fixture-reader\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s.control("user", "add", "reader-fixture", "--groups", "local.carried", "--password-file", password)
	setDownstream(t, s.binary, s.site, fixture.address, "--tls-ca", fixture.ca)
	subscribeDownstream(t, s.binary, s.site)
	s.control("peer", "pause", "down", "outbound")
	return s
}

func (s *syncRoundSite) control(args ...string) string {
	s.t.Helper()
	return controlTestCommand(s.t, s.binary, s.site, true, args...)
}

func (s *syncRoundSite) start() {
	s.t.Helper()
	s.log = &daemonLog{}
	s.process, s.stopped = startLoggedControlTestProcess(s.t, s.binary, s.site, io.MultiWriter(os.Stderr, s.log))
}

// stop shuts the daemon down cleanly. It does nothing once stopped.
func (s *syncRoundSite) stop() {
	s.t.Helper()
	if s.process == nil {
		return
	}
	_ = s.process.Signal(syscall.SIGTERM)
	select {
	case err := <-s.stopped:
		if err != nil {
			s.t.Errorf("stop gonn: %v", err)
		}
	case <-time.After(daemonWait(5 * time.Second)):
		_ = s.process.Kill()
		<-s.stopped
		s.t.Error("daemon did not stop")
	}
	s.process = nil
}

// syncCounts is one reading of the sync counters in gonn stats.
type syncCounts struct {
	rounds, cycbuff, metadata, queue int
}

func (c syncCounts) minus(o syncCounts) syncCounts {
	return syncCounts{c.rounds - o.rounds, c.cycbuff - o.cycbuff, c.metadata - o.metadata, c.queue - o.queue}
}

func (s *syncRoundSite) counts() syncCounts {
	s.t.Helper()
	stats := s.control("stats")
	number := func(name string) int {
		s.t.Helper()
		n, err := strconv.Atoi(statsLine(s.t, stats, name))
		if err != nil {
			s.t.Fatalf("stats %q: %v", name, err)
		}
		return n
	}
	queue := 0
	if strings.Contains(stats, "database queue down syncs: ") {
		queue = number("database queue down syncs")
	}
	return syncCounts{
		rounds: number("sync rounds"), cycbuff: number("spool default syncs"),
		metadata: number("database metadata syncs"), queue: queue,
	}
}

// waitRounds waits until at least n more rounds have finished, and returns
// the counts then.
func (s *syncRoundSite) waitRounds(n int) syncCounts {
	s.t.Helper()
	want := s.counts().rounds + n
	deadline := time.Now().Add(daemonWait(10 * time.Second))
	for {
		counts := s.counts()
		if counts.rounds >= want {
			return counts
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("only %d of %d sync rounds ran", counts.rounds, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// feed offers articles one at a time with IHAVE, each acknowledged with
// 235, until count articles are filed or for at least duration, whichever
// the caller sets; a zero limit is no limit. It returns the Message-IDs.
func (s *syncRoundSite) feed(prefix string, count int, duration, pause time.Duration, body string) []string {
	ids, _ := s.timedFeed(prefix, count, duration, pause, body)
	return ids
}

// timedFeed is feed, and also returns how long the articles took, from the
// first offer to the last reply, without the connection setup.
func (s *syncRoundSite) timedFeed(prefix string, count int, duration, pause time.Duration, body string) ([]string, time.Duration) {
	s.t.Helper()
	conn, reader := dialIHAVEPeer(s.t, s.binary, s.site)
	defer conn.Close()
	var ids []string
	started := time.Now()
	for i := 0; (count == 0 || i < count) && (duration == 0 || time.Since(started) < duration); i++ {
		id := fmt.Sprintf("<%s-%04d@example.net>", prefix, i)
		offerArticle(s.t, conn, reader, id, ihaveArticle(id, "local.carried", time.Now(), "", body), 235)
		ids = append(ids, id)
		time.Sleep(pause)
	}
	return ids, time.Since(started)
}

func (s *syncRoundSite) newsreader() (net.Conn, *bufio.Reader) {
	s.t.Helper()
	conn, read := connectReaderFixture(s.t, s.site, transitTestAddress(s.t, s.control("stats"), "reader implicit TLS"), false)
	readerFixtureAuth(s.t, conn, read, "reader-fixture", "fixture-reader", 281)
	return conn, read
}

func TestSyncRoundsFollowTheIntervalUnderASteadyFeed(t *testing.T) {
	const interval = 200 * time.Millisecond
	t.Setenv("GONN_SYNC_INTERVAL", interval.String())
	t.Setenv("GONN_SYNC_BYTES", "1GiB")
	s := newSyncRoundSite(t)
	s.feed("warm-up", 1, 0, 0, "opens the queue\r\n")
	s.waitRounds(2)

	// The counts are read before and after the feed. Reading them and
	// connecting take time, more so in a race-built daemon, so the rounds
	// are bounded by the window between the readings, and the syncs by
	// the time the articles were written.
	outerStart := time.Now()
	before := s.counts()
	ids, writing := s.timedFeed("steady", 0, 2*time.Second, 2*time.Millisecond, "steady feed\r\n")
	got := s.counts().minus(before)
	outer := time.Since(outerStart)
	t.Logf("%d articles written in %s, counts read %s apart: %+v", len(ids), writing.Round(time.Millisecond), outer.Round(time.Millisecond), got)

	if most, least := int(outer/interval)+2, int(writing/interval)/2; got.rounds < least || got.rounds > most {
		t.Errorf("%d rounds while articles were written for %s and in %s overall; want about one per %s", got.rounds, writing, outer, interval)
	}
	if got.rounds*5 > len(ids) {
		t.Errorf("%d rounds for %d articles; want far fewer rounds than articles", got.rounds, len(ids))
	}
	// Each round while articles were written synced every store, and no
	// store was synced outside a round. The round syncs them in group
	// order: cycbuffs, then metadata, then queues. A round that starts
	// between an article's cycbuff write and its commits finds only part
	// of the stores changed, so the counts may fall short by a round at
	// each edge of the feed.
	for name, syncs := range map[string]int{"cycbuff": got.cycbuff, "metadata": got.metadata, "queue": got.queue} {
		if syncs > got.rounds || syncs < int(writing/interval)-2 {
			t.Errorf("%s synced %d times in %d rounds, %s of them writing; want once per round with writes", name, syncs, got.rounds, writing)
		}
	}
}

func TestIdleSiteSyncsNoFile(t *testing.T) {
	t.Setenv("GONN_SYNC_INTERVAL", "50ms")
	t.Setenv("GONN_SYNC_BYTES", "1GiB")
	s := newSyncRoundSite(t)
	s.feed("before-idle", 3, 0, 0, "written before the site idles\r\n")
	// Wait for the round that covers the feed.
	settled := s.waitRounds(2)
	if settled.cycbuff == 0 || settled.metadata == 0 || settled.queue == 0 {
		t.Fatalf("the feed was not synced: %+v", settled)
	}
	idle := s.waitRounds(10).minus(settled)
	if idle.cycbuff != 0 || idle.metadata != 0 || idle.queue != 0 {
		t.Fatalf("an idle site synced files over %d rounds: %+v", idle.rounds, idle)
	}
}

func TestSyncBytesStartRoundsThatSyncTheDatabases(t *testing.T) {
	t.Setenv("GONN_SYNC_INTERVAL", "1h")
	t.Setenv("GONN_SYNC_BYTES", "16KiB")
	s := newSyncRoundSite(t)
	before := s.counts()
	body := strings.Repeat("sixty-four bytes of article body to pass the sync bytes soon\r\n", 32)
	ids := s.feed("early", 100, 0, 0, body)
	// The feed wrote about 200 KiB, so about twelve rounds start early.
	// Wait for the last of them to finish.
	time.Sleep(daemonWait(100 * time.Millisecond))
	got := s.counts().minus(before)
	t.Logf("%d articles of %d bytes: %+v", len(ids), len(body), got)
	if got.rounds < 5 {
		t.Fatalf("%d rounds with an hour's interval and 16 KiB sync bytes; want about twelve", got.rounds)
	}
	if got.cycbuff < got.rounds-1 || got.cycbuff > got.rounds {
		t.Errorf("cycbuff synced %d times in %d early rounds", got.cycbuff, got.rounds)
	}
	for name, syncs := range map[string]int{"metadata": got.metadata, "queue": got.queue} {
		if syncs < got.rounds-1 || syncs > got.rounds {
			t.Errorf("%s synced %d times in %d early rounds; want every early round to sync it", name, syncs, got.rounds)
		}
	}
}

func TestCleanStopSyncsEveryStoreInAFinalRound(t *testing.T) {
	t.Setenv("GONN_SYNC_INTERVAL", "1h")
	t.Setenv("GONN_SYNC_BYTES", "1GiB")
	s := newSyncRoundSite(t)
	ids := s.feed("final", 20, 0, 0, "synced by the final round\r\n")
	if got := s.counts(); got.rounds != 0 || got.cycbuff != 0 || got.metadata != 0 || got.queue != 0 {
		t.Fatalf("stores synced before the stop with an hour's interval: %+v", got)
	}
	s.stop()
	if n := s.log.count("INFO sync rounds stopped rounds=1"); n != 1 {
		t.Fatalf("the clean stop did not log one final round:\n%s", strings.Join(s.log.lines(), "\n"))
	}

	t.Setenv("GONN_SYNC_INTERVAL", "50ms")
	s.start()
	after := s.waitRounds(5)
	if after.cycbuff != 0 || after.metadata != 0 || after.queue != 0 {
		t.Errorf("stores had unsynced writes after a clean stop and restart: %+v", after)
	}
	conn, read := s.newsreader()
	defer conn.Close()
	for _, id := range ids {
		lines := browseLines(t, conn, read, "ARTICLE "+id, "220")
		if len(lines) == 0 || lines[len(lines)-1] != "synced by the final round" {
			t.Errorf("ARTICLE %s after restart: %q", id, lines)
		}
	}
	if waiting := s.control("peer", "status", "down"); !strings.Contains(waiting, fmt.Sprintf("outbound queue: %d waiting", len(ids))) {
		t.Errorf("downstream queue after restart: %q; want %d waiting", waiting, len(ids))
	}
}
