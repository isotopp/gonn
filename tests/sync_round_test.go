package tests

import (
	"bufio"
	"context"
	"encoding/json"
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

	// The fixture's command helper is named control.
	controlsocket "gonn/internal/control"
	"gonn/internal/management"
)

// The daemon runs one sync round over the cycbuffs, the article store, the
// metadata database and the peer queues (ADR 0001 of the durability epic).
// These tests read the round and per-store sync counts from gonn stats on a
// site with one cycbuff ("default"), the article store, the metadata database,
// and one paused downstream ("down") whose queue takes every article. Filing
// does not change the metadata database, so the rounds of a feed skip it.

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
	s.control("config", "set", "path-identity", "submit.example.net")
	s.control("group", "add", "local.carried")
	s.control("config", "set", "reader.implicit-tls", "127.0.0.1:0")
	s.control("config", "set", "reader.enabled", "true")
	password := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(password, []byte("fixture-reader\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s.control("reader", "add", "reader-fixture", "--groups", "local.carried", "--password-file", password)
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
	case <-time.After(daemonGuard()):
		_ = s.process.Kill()
		<-s.stopped
		s.t.Error("daemon did not stop")
	}
	s.process = nil
}

// syncCounts is one reading of the sync counters in gonn stats.
type syncCounts struct {
	rounds, cycbuff, articles, metadata, queue int
}

func (c syncCounts) minus(o syncCounts) syncCounts {
	return syncCounts{c.rounds - o.rounds, c.cycbuff - o.cycbuff, c.articles - o.articles, c.metadata - o.metadata, c.queue - o.queue}
}

// counts reads the counters over the control socket, from the test
// process: a gonn command would add its start, a second or more for a
// race-built one on a busy machine, to the time between two readings.
func (s *syncRoundSite) counts() syncCounts {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), daemonGuard())
	defer cancel()
	stats := socketStats(s.t, ctx, s.site)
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
		articles: number("database articles syncs"), metadata: number("database metadata syncs"), queue: queue,
	}
}

// socketStats is socketCounters, rendered as gonn stats prints it.
func socketStats(t *testing.T, ctx context.Context, site string) string {
	t.Helper()
	return socketCounters(t, ctx, site).Text()
}

// socketCounters reads the counters of gonn stats over the control socket.
// The stats action replies with data, not text, so control.Call would return
// nothing.
func socketCounters(t *testing.T, ctx context.Context, site string) management.Counters {
	t.Helper()
	resp, err := controlsocket.Exchange(ctx, site, controlsocket.Request{Action: "stats"})
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	var reply struct{ management.Counters }
	if err := json.Unmarshal(resp.Data, &reply); err != nil {
		t.Fatalf("stats data: %v\n%s", err, resp.Data)
	}
	return reply.Counters
}

// waitRounds waits until at least n more rounds have finished, and returns
// the counts then.
func (s *syncRoundSite) waitRounds(n int) syncCounts {
	s.t.Helper()
	want := s.counts().rounds + n
	var counts syncCounts
	waitUntil(s.t, fmt.Sprintf("%d sync rounds", want), func() (bool, any) {
		counts = s.counts()
		return counts.rounds >= want, counts
	})
	return counts
}

// finishedSince waits until no round is half done, so that every store
// synced since the reading before was synced by a finished round, and
// returns the counts since before. A round counts its store syncs as it
// makes them and itself when it ends, so in between a store shows more
// syncs than rounds.
func (s *syncRoundSite) finishedSince(before syncCounts) syncCounts {
	s.t.Helper()
	var got syncCounts
	waitUntil(s.t, "the last sync round to finish", func() (bool, any) {
		got = s.counts().minus(before)
		return got.cycbuff <= got.rounds && got.articles <= got.rounds && got.metadata <= got.rounds && got.queue <= got.rounds, got
	})
	return got
}

// roundPeriod is the time from one round's start to the next: the
// interval, or the longest round of the run when rounds take longer than
// the interval, since the next tick waits for a round to finish. A busy
// machine can stall a single file sync for a second.
func (s *syncRoundSite) roundPeriod(interval time.Duration) time.Duration {
	s.t.Helper()
	value := statsLine(s.t, s.control("stats"), "sync round p99")
	if value == "none" {
		return interval
	}
	longest, err := time.ParseDuration(value)
	if err != nil {
		s.t.Fatalf("stats sync round p99 %q: %v", value, err)
	}
	return max(interval, longest)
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
	return s.timedFeedOn(conn, reader, prefix, count, duration, pause, body)
}

// timedFeedOn is timedFeed on a connection the caller has opened.
func (s *syncRoundSite) timedFeedOn(conn net.Conn, reader *bufio.Reader, prefix string, count int, duration, pause time.Duration, body string) ([]string, time.Duration) {
	s.t.Helper()
	var ids []string
	started := time.Now()
	for i := 0; (count == 0 || i < count) && (duration == 0 || time.Since(started) < duration); i++ {
		id := fmt.Sprintf("<%s-%04d@example.net>", prefix, i)
		offerArticle(s.t, conn, reader, id, ihaveArticle(id, "local.carried", time.Now(), "", body), 235)
		ids = append(ids, id)
		// Pacing: the caller spreads the articles over time.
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
	t.Parallel()
	const interval = 200 * time.Millisecond
	setDaemonEnv(t, "GONN_SYNC_INTERVAL", interval.String())
	setDaemonEnv(t, "GONN_SYNC_BYTES", "1GiB")
	s := newSyncRoundSite(t)
	s.feed("warm-up", 1, 0, 0, "opens the queue\r\n")
	s.waitRounds(2)

	// The rounds are counted between a reading just before the first
	// article and one just after the last, with the connection set up
	// before, so the window is the feed's own. Counted over a window that
	// also held the connection's setup and the gonn commands, as before,
	// the rounds of several seconds without articles were set against the
	// articles of two: on a busy machine, where the feed slowed to a few
	// dozen articles, that failed "far fewer rounds than articles".
	conn, reader := dialIHAVEPeer(t, s.binary, s.site)
	defer conn.Close()
	windowStart := time.Now()
	before := s.counts()
	ids, writing := s.timedFeedOn(conn, reader, "steady", 0, 2*time.Second, 2*time.Millisecond, "steady feed\r\n")
	rounds := s.counts().rounds - before.rounds
	window := time.Since(windowStart)
	// The syncs are compared with finished rounds only.
	got := s.finishedSince(before)
	// Rounds come no more often than the interval, and no less often than
	// the round time allows: on a slow machine a round can outlast the
	// interval, and the lower bounds count in periods of the longest one.
	period := s.roundPeriod(interval)
	t.Logf("%d articles written in %s, %d rounds in the %s between the readings, rounds at most %s apart; finished: %+v", len(ids), writing.Round(time.Millisecond), rounds, window.Round(time.Millisecond), period, got)

	// Nothing but the ticker starts a round here: the sync bytes are out
	// of reach and nothing waits for a round. A round per article would
	// exceed the upper bound as soon as the feed writes more articles
	// than the interval allows rounds, and TestCleanStopSyncsEveryStoreInAFinalRound
	// shows 20 articles start no round at all with an hour's interval.
	// A fixed ratio of articles to rounds is not checked: the articles
	// per interval depend on the machine, not on the rounds.
	if most, least := int(window/interval)+2, int(writing/period)/2; rounds < least || rounds > most {
		t.Errorf("%d rounds in the %s between the readings, articles written for %s; want about one per %s, at least one per %s (%d articles)", rounds, window, writing, interval, period, len(ids))
	}
	// Each round while articles were written synced every store, and no
	// store was synced outside a round. The round syncs them in group
	// order: cycbuffs, then articles, then queues. A round that starts
	// between an article's cycbuff write and its commits finds only part
	// of the stores changed, so the counts may fall short by a round at
	// each edge of the feed.
	for name, syncs := range map[string]int{"cycbuff": got.cycbuff, "articles": got.articles, "queue": got.queue} {
		if syncs > got.rounds || syncs < int(writing/period)-2 {
			t.Errorf("%s synced %d times in %d rounds, %s of them writing; want once per round with writes", name, syncs, got.rounds, writing)
		}
	}
	if got.metadata != 0 {
		t.Errorf("metadata synced %d times although no control table changed", got.metadata)
	}
}

func TestIdleSiteSyncsNoFile(t *testing.T) {
	t.Parallel()
	setDaemonEnv(t, "GONN_SYNC_INTERVAL", "50ms")
	setDaemonEnv(t, "GONN_SYNC_BYTES", "1GiB")
	s := newSyncRoundSite(t)
	s.feed("before-idle", 3, 0, 0, "written before the site idles\r\n")
	// Wait for the round that covers the feed.
	settled := s.waitRounds(2)
	if settled.cycbuff == 0 || settled.articles == 0 || settled.metadata == 0 || settled.queue == 0 {
		t.Fatalf("the setup and the feed were not synced: %+v", settled)
	}
	idle := s.waitRounds(10).minus(settled)
	if idle.cycbuff != 0 || idle.articles != 0 || idle.metadata != 0 || idle.queue != 0 {
		t.Fatalf("an idle site synced files over %d rounds: %+v", idle.rounds, idle)
	}
}

func TestSyncBytesStartRoundsThatSyncTheDatabases(t *testing.T) {
	t.Parallel()
	setDaemonEnv(t, "GONN_SYNC_INTERVAL", "1h")
	setDaemonEnv(t, "GONN_SYNC_BYTES", "16KiB")
	s := newSyncRoundSite(t)
	before := s.counts()
	body := strings.Repeat("sixty-four bytes of article body to pass the sync bytes soon\r\n", 32)
	// Each batch writes about 20 KiB, so it starts a round early. The
	// round is waited for before the next batch, so that a slow round
	// cannot take in the bytes of several batches.
	const batches = 5
	var ids []string
	for batch := range batches {
		from := s.counts()
		ids = append(ids, s.feed(fmt.Sprintf("early-%d", batch), 10, 0, 0, body)...)
		waitUntil(t, "a round started by the sync bytes", func() (bool, any) {
			now := s.counts()
			return now.rounds > from.rounds, now.minus(from)
		})
	}
	got := s.finishedSince(before)
	t.Logf("%d articles of %d bytes: %+v", len(ids), len(body), got)
	if got.rounds < batches {
		t.Fatalf("%d rounds with an hour's interval and 16 KiB sync bytes; want one per batch, %d", got.rounds, batches)
	}
	if got.cycbuff < got.rounds-1 || got.cycbuff > got.rounds {
		t.Errorf("cycbuff synced %d times in %d early rounds", got.cycbuff, got.rounds)
	}
	for name, syncs := range map[string]int{"articles": got.articles, "queue": got.queue} {
		if syncs < got.rounds-1 || syncs > got.rounds {
			t.Errorf("%s synced %d times in %d early rounds; want every early round to sync it", name, syncs, got.rounds)
		}
	}
}

func TestCleanStopSyncsEveryStoreInAFinalRound(t *testing.T) {
	t.Parallel()
	setDaemonEnv(t, "GONN_SYNC_INTERVAL", "1h")
	setDaemonEnv(t, "GONN_SYNC_BYTES", "1GiB")
	s := newSyncRoundSite(t)
	ids := s.feed("final", 20, 0, 0, "synced by the final round\r\n")
	if got := s.counts(); got.rounds != 0 || got.cycbuff != 0 || got.articles != 0 || got.metadata != 0 || got.queue != 0 {
		t.Fatalf("stores synced before the stop with an hour's interval: %+v", got)
	}
	s.stop()
	if n := s.log.count("INFO sync rounds stopped rounds=1"); n != 1 {
		t.Fatalf("the clean stop did not log one final round:\n%s", strings.Join(s.log.lines(), "\n"))
	}

	setDaemonEnv(t, "GONN_SYNC_INTERVAL", "50ms")
	s.start()
	after := s.waitRounds(5)
	if after.cycbuff != 0 || after.articles != 0 || after.metadata != 0 {
		t.Errorf("stores had unsynced writes after a clean stop and restart: %+v", after)
	}
	// A queue cannot tell whether an earlier process has synced its files, so it
	// syncs them once.
	if after.queue != 1 {
		t.Errorf("the queue was synced %d times after a restart; want once", after.queue)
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
