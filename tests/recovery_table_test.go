package tests

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gonn/internal/articles"
	"gonn/internal/disksync"
)

// The tests in this file show each handled row of the recovery table in
// the handbook's crash recovery chapter. Each builds a disagreement
// between the stores on a stopped site, by restoring one store from a copy
// taken at an earlier clean stop of the same site, and starts gonn on it.
//
// A power loss can roll back a cycbuff's records but not its cursor: the
// spool syncs every cursor reservation before it writes a record beneath
// it. A cycbuff "from before" is therefore its data area from the earlier
// copy under its header and cursor pages from the later stop. Restoring
// the whole file would also move the write position back, which no power
// loss does, and later filings would reuse positions the metadata still
// names.

// recoveryBody is the body of every fixture article filed before the
// disagreement, so that each takes one record slot.
const recoveryBody = "recovery fixture\r\n"

// newRecoveryFixture is a site whose catch-all rule files into a single
// cycbuff, "main", with room for forty fixture articles. A downstream peer
// "down" receives every article but cannot be reached, so its queue keeps
// what was filed, and a newsreader may read every group.
func newRecoveryFixture(t *testing.T) *ringFixture {
	t.Helper()
	f := newRingFixtureOf(t, []ringMember{{"main", 40, 0}}, recoveryBody)
	f.enableDownstreamAndReader()
	return f
}

// enableDownstreamAndReader adds the unreachable downstream "down" and the
// newsreader "reader-fixture".
func (f *ringFixture) enableDownstreamAndReader() {
	f.t.Helper()
	ca := newDownstreamFixture(f.t, false, nil).ca
	setDownstream(f.t, f.binary, f.site, "127.0.0.1:1", "--tls-ca", ca)
	subscribeDownstream(f.t, f.binary, f.site)
	secret := filepath.Join(f.t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-reader\n"), 0600); err != nil {
		f.t.Fatal(err)
	}
	controlTestCommand(f.t, f.binary, f.site, true, "reader", "add", "reader-fixture", "--groups", "*", "--password-file", secret)
	controlTestCommand(f.t, f.binary, f.site, true, "config", "set", "reader.enabled", "true")
}

// newsreader connects and logs in as the fixture newsreader.
func (f *ringFixture) newsreader() (net.Conn, *bufio.Reader) {
	f.t.Helper()
	status := controlTestCommand(f.t, f.binary, f.site, true, "stats")
	conn, reader := connectReaderFixture(f.t, f.site, transitTestAddress(f.t, status, "NNTP implicit TLS"), false)
	readerFixtureAuth(f.t, conn, reader, "reader-fixture", "fixture-reader", 281)
	return conn, reader
}

// retrieve asks a newsreader for the body of fixture article i. It returns
// the body, or false if the reader is told the article does not exist.
func (f *ringFixture) retrieve(i int) (string, bool) {
	f.t.Helper()
	conn, reader := f.newsreader()
	defer conn.Close()
	if _, err := fmt.Fprintf(conn, "BODY %s\r\n", ringID(i)); err != nil {
		f.t.Fatal(err)
	}
	line, err := reader.ReadString('\n')
	if err != nil {
		f.t.Fatal(err)
	}
	switch {
	case strings.HasPrefix(line, "430 "):
		return "", false
	case !strings.HasPrefix(line, "222 "):
		f.t.Fatalf("BODY %s: %q", ringID(i), line)
	}
	var body strings.Builder
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			f.t.Fatal(err)
		}
		if line == ".\r\n" {
			return body.String(), true
		}
		body.WriteString(strings.TrimPrefix(line, "."))
	}
}

// expectRetrievable checks that a newsreader gets the fixture body of each
// article in ids.
func (f *ringFixture) expectRetrievable(ids ...int) {
	f.t.Helper()
	for _, i := range ids {
		if body, found := f.retrieve(i); !found || body != f.body {
			f.t.Errorf("%s: newsreader got %q, %v; want the fixture body", ringID(i), body, found)
		}
	}
}

// expectUnavailable checks that a newsreader is told that each article in
// ids does not exist.
func (f *ringFixture) expectUnavailable(ids ...int) {
	f.t.Helper()
	for _, i := range ids {
		if body, found := f.retrieve(i); found {
			f.t.Errorf("%s: newsreader got %q; want 430", ringID(i), body)
		}
	}
}

// groupStatus returns the newsreader's GROUP reply for local.carried.
func (f *ringFixture) groupStatus() string {
	f.t.Helper()
	conn, reader := f.newsreader()
	defer conn.Close()
	if _, err := fmt.Fprint(conn, "GROUP local.carried\r\n"); err != nil {
		f.t.Fatal(err)
	}
	line, err := reader.ReadString('\n')
	if err != nil {
		f.t.Fatal(err)
	}
	return strings.TrimSuffix(line, "\r\n")
}

// articleAt returns the Message-ID a newsreader finds under article number
// n of local.carried, or "" if there is none.
func (f *ringFixture) articleAt(n int) string {
	f.t.Helper()
	conn, reader := f.newsreader()
	defer conn.Close()
	if _, err := fmt.Fprint(conn, "GROUP local.carried\r\n"); err != nil {
		f.t.Fatal(err)
	}
	expectNNTPResponse(f.t, reader, 211)
	if _, err := fmt.Fprintf(conn, "STAT %d\r\n", n); err != nil {
		f.t.Fatal(err)
	}
	line, err := reader.ReadString('\n')
	if err != nil {
		f.t.Fatal(err)
	}
	fields := strings.Fields(line)
	if len(fields) < 3 || fields[0] != "223" {
		return ""
	}
	return fields[2]
}

// expectDelivered points "down" at a reachable downstream and checks that
// it is offered exactly the articles in ids, and that the queue empties.
func (f *ringFixture) expectDelivered(ids ...int) {
	f.t.Helper()
	downstream := newDownstreamFixture(f.t, false, nil)
	setDownstream(f.t, f.binary, f.site, downstream.address, "--tls-ca", downstream.ca)
	var got, want []string
	for _, i := range ids {
		want = append(want, ringID(i))
	}
	for range ids {
		event := downstream.receive(f.t)
		if event.kind != "article" {
			f.t.Fatalf("unexpected downstream event: %+v", event)
		}
		got = append(got, event.id)
	}
	waitDownstreamQueueEmpty(f.t, f.site)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		f.t.Errorf("downstream received %v; want %v", got, want)
	}
	// Nothing marks a delivery that does not happen: watch for a while.
	select {
	case extra := <-downstream.events:
		f.t.Errorf("downstream received more: %+v", extra)
	case <-time.After(daemonWait(200 * time.Millisecond)):
	}
	setDownstream(f.t, f.binary, f.site, "127.0.0.1:1")
}

// storeCopy is a copy of a stopped site's stores: the article store, the
// metadata database, the cycbuffs and the peer queues, at their paths below the site.
type storeCopy string

// copyStores copies the stores of the stopped site.
func (f *ringFixture) copyStores() storeCopy {
	f.t.Helper()
	if f.running {
		f.t.Fatal("copy the stores of a running site")
	}
	dir := storeCopy(f.t.TempDir())
	for _, pattern := range []string{"storage/metadata.sqlite*", "storage/articles.pebble/*", "storage/*.cycbuff", "storage/queues/*/*"} {
		paths, err := filepath.Glob(filepath.Join(f.site, pattern))
		if err != nil {
			f.t.Fatal(err)
		}
		for _, path := range paths {
			relative, err := filepath.Rel(f.site, path)
			if err != nil {
				f.t.Fatal(err)
			}
			copyFixtureFile(f.t, path, filepath.Join(string(dir), relative))
		}
	}
	return dir
}

// restoreDatabase puts back a SQLite database with its write-ahead log and
// shared-memory files as they were in the copy.
func (f *ringFixture) restoreDatabase(from storeCopy, relative string) {
	f.t.Helper()
	for _, suffix := range []string{"", "-wal", "-shm"} {
		source := filepath.Join(string(from), relative+suffix)
		target := filepath.Join(f.site, relative+suffix)
		if _, err := os.Stat(source); os.IsNotExist(err) {
			if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
				f.t.Fatal(err)
			}
			continue
		}
		copyFixtureFile(f.t, source, target)
	}
}

// restoreMetadata rolls the article store and the metadata database back to
// the copy.
func (f *ringFixture) restoreMetadata(from storeCopy) {
	f.t.Helper()
	f.restoreDatabase(from, filepath.Join("storage", "metadata.sqlite"))
	relative := filepath.Join("storage", articles.Dirname)
	if err := os.RemoveAll(filepath.Join(f.site, relative)); err != nil {
		f.t.Fatal(err)
	}
	files, err := os.ReadDir(filepath.Join(string(from), relative))
	if err != nil {
		f.t.Fatal(err)
	}
	for _, file := range files {
		copyFixtureFile(f.t, filepath.Join(string(from), relative, file.Name()), filepath.Join(f.site, relative, file.Name()))
	}
}

// restoreCycbuffRecords rolls the records of each named cycbuff back to
// the copy, as a power loss before their sync leaves them. The header and
// the cursor pages stay as they are.
func (f *ringFixture) restoreCycbuffRecords(from storeCopy, members ...string) {
	f.t.Helper()
	for _, member := range members {
		relative := filepath.Join("storage", member+".cycbuff")
		older, err := os.ReadFile(filepath.Join(string(from), relative))
		if err != nil {
			f.t.Fatal(err)
		}
		file, err := os.OpenFile(filepath.Join(f.site, relative), os.O_RDWR, 0)
		if err != nil {
			f.t.Fatal(err)
		}
		_, err = file.WriteAt(older[ringDataStart:], ringDataStart)
		if err = errors.Join(err, file.Close()); err != nil {
			f.t.Fatal(err)
		}
	}
}

func copyFixtureFile(t *testing.T, source, target string) {
	t.Helper()
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, data, 0600); err != nil {
		t.Fatal(err)
	}
}

// restoreQueue rolls the queue of "down" back to the copy.
func (f *ringFixture) restoreQueue(from storeCopy) {
	f.t.Helper()
	path := peerQueuePath(f.site, "down")
	if err := os.RemoveAll(path); err != nil {
		f.t.Fatal(err)
	}
	if err := os.CopyFS(path, os.DirFS(peerQueuePath(string(from), "down"))); err != nil {
		f.t.Fatal(err)
	}
}

// queueFile returns the one file of the queue of "down" with the suffix.
func (f *ringFixture) queueFile(suffix string) string {
	f.t.Helper()
	found, err := filepath.Glob(filepath.Join(peerQueuePath(f.site, "down"), "*"+suffix))
	if err != nil || len(found) != 1 {
		f.t.Fatalf("files of the queue with %s: %v, %v; want one", suffix, found, err)
	}
	return found[0]
}

// daemonLog collects what the daemon logs.
type daemonLog struct {
	mu   sync.Mutex
	data bytes.Buffer
}

func (l *daemonLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.data.Write(p)
}

// lines returns the logged lines without their timestamps.
func (l *daemonLog) lines() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var lines []string
	for line := range strings.Lines(l.data.String()) {
		line = strings.TrimSuffix(line, "\n")
		// The standard logger starts each line with "2006/01/02 15:04:05 ".
		if fields := strings.SplitN(line, " ", 3); len(fields) == 3 && strings.Count(fields[0], "/") == 2 {
			line = fields[2]
		}
		lines = append(lines, line)
	}
	return lines
}

// count returns how many logged lines contain message.
func (l *daemonLog) count(message string) int {
	n := 0
	for _, line := range l.lines() {
		if strings.Contains(line, message) {
			n++
		}
	}
	return n
}

// expectNoRepeats fails if a warning or error was logged more than once.
// A recovery that loops logs the same line again and again.
func (l *daemonLog) expectNoRepeats(t *testing.T) {
	t.Helper()
	seen := make(map[string]int)
	for _, line := range l.lines() {
		// A build without disk syncs says so at each start.
		if strings.Contains(line, "tag="+disksync.Tag) {
			continue
		}
		// So does one that finds no GnuPG 1.4, as on most machines.
		if strings.HasPrefix(line, "WARN signatures of control messages are not checked ") {
			continue
		}
		// The downstream of these tests refuses connections until a test
		// points it elsewhere, so each start logs that once.
		if strings.HasPrefix(line, "WARN outbound connection failed ") {
			continue
		}
		if strings.HasPrefix(line, "WARN ") || strings.HasPrefix(line, "ERROR ") {
			seen[line]++
		}
	}
	for line, n := range seen {
		if n > 1 {
			t.Errorf("logged %d times: %s", n, line)
		}
	}
}

// recordLog starts collecting the daemon's log from its next start.
func (f *ringFixture) recordLog() *daemonLog {
	log := &daemonLog{}
	f.log = log
	return log
}

// History row, body missing or damaged: the cycbuff loses the records of
// articles 3 to 5, while the metadata keeps their history rows and the
// queue their delivery entries. The record check makes them unavailable
// to newsreaders and to delivery, a new offer is refused because history
// knows the Message-ID, and expiry clears the references once, as damaged
// records that move no ring horizon.
func TestRecoveryClearsHistoryRowsWhoseBodyWasLost(t *testing.T) {
	t.Parallel()
	f := newRecoveryFixture(t)
	f.file(0, 2)
	f.stop()
	before := f.copyStores()
	f.start()
	f.file(3, 5)
	f.stop()
	f.restoreCycbuffRecords(before, "main")

	log := f.recordLog()
	f.start()
	f.expectRetrievable(0, 1, 2)
	f.expectUnavailable(3, 4, 5)
	f.expectDelivered(0, 1, 2)
	f.file(6, 7)
	sendNNTPCommand(t, f.conn, f.reader, "IHAVE "+ringID(3), 435)
	f.expectRetrievable(6, 7)

	controlTestCommand(t, f.binary, f.site, true, "storage", "expire")
	f.expectCleared(3, 4, 5)
	f.expectReferenced(0, 2)
	f.expectReferenced(6, 7)
	f.expectHorizon(0)
	controlTestCommand(t, f.binary, f.site, true, "storage", "expire")
	f.stop()
	f.start()
	controlTestCommand(t, f.binary, f.site, true, "storage", "expire")
	f.expectRetrievable(0, 1, 2, 6, 7)
	if n := len(waitLogLines(t, log, "cleared references to damaged buffer records")); n != 1 {
		t.Errorf("expiry logged the damaged records %d times; want once", n)
	}
	log.expectNoRepeats(t)
}

// Queue entry, article missing: the metadata loses articles 3 to 5, while
// the downstream's queue keeps their delivery entries. Delivery settles
// those entries without offering them, and the queue empties.
func TestRecoverySettlesQueueEntriesWhoseArticleIsMissing(t *testing.T) {
	t.Parallel()
	f := newRecoveryFixture(t)
	f.file(0, 2)
	f.stop()
	before := f.copyStores()
	f.start()
	f.file(3, 5)
	f.stop()
	f.restoreMetadata(before)

	log := f.recordLog()
	f.start()
	f.expectDelivered(0, 1, 2)
	f.stop()
	f.start()
	f.file(6, 6)
	f.expectDelivered(6)
	log.expectNoRepeats(t)
}

// The queue, damaged in the ways a power loss can: it is older than the article
// store, its last line is torn, its end is zeros, or its progress is lost. gonn
// opens it each time, loses only the entries that are damaged, and offers
// articles again only if their progress is lost. The package tests of peerqueue
// have the variants.
func TestRecoveryOpensADamagedQueue(t *testing.T) {
	t.Parallel()
	f := newRecoveryFixture(t)
	f.file(0, 2)
	f.stop()
	before := f.copyStores()
	f.start()
	f.file(3, 5)
	f.stop()
	log := f.recordLog()

	f.restoreQueue(before)
	f.start()
	f.expectRetrievable(3, 4, 5)
	f.expectDelivered(0, 1, 2)

	// While the peer is paused nobody takes the entries. If the progress counted
	// them as taken, it would be dropped with the torn line.
	setOutbound := func(action string) {
		controlTestCommand(t, f.binary, f.site, true, "peer", action, "down", "outbound")
	}
	setOutbound("pause")
	f.file(6, 7)
	sendNNTPCommand(t, f.conn, f.reader, "IHAVE "+ringID(3), 435)
	f.stop()
	segment, err := os.ReadFile(f.queueFile(".segment"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.queueFile(".segment"), segment[:len(segment)-5], 0600); err != nil {
		t.Fatal(err)
	}
	f.start()
	setOutbound("resume")
	f.expectDelivered(6)

	setOutbound("pause")
	f.file(8, 9)
	f.stop()
	if segment, err = os.ReadFile(f.queueFile(".segment")); err != nil {
		t.Fatal(err)
	}
	lastLine := bytes.LastIndexByte(segment[:len(segment)-1], '\n') + 1
	clear(segment[lastLine:])
	if err := os.WriteFile(f.queueFile(".segment"), segment, 0600); err != nil {
		t.Fatal(err)
	}
	f.start()
	setOutbound("resume")
	f.expectDelivered(8)

	f.stop()
	if err := os.Remove(f.queueFile(".progress")); err != nil {
		t.Fatal(err)
	}
	f.start()
	f.file(10, 10)
	f.expectDelivered(0, 1, 2, 6, 8, 10)
	log.expectNoRepeats(t)
}

// Body without a history row: the metadata loses articles 3 to 5, while
// the cycbuff keeps their records. Those records are harmless. A peer's
// new offer of article 3 is accepted and filed after them, and a
// newsreader gets the new copy.
func TestRecoveryAcceptsAnArticleWhoseBodyOutlivedItsHistory(t *testing.T) {
	t.Parallel()
	f := newRecoveryFixture(t)
	f.file(0, 2)
	f.stop()
	before := f.copyStores()
	f.start()
	f.file(3, 5)
	f.stop()
	f.restoreMetadata(before)

	log := f.recordLog()
	f.start()
	f.expectUnavailable(3, 4, 5)
	f.conn, f.reader = dialIHAVEPeer(t, f.binary, f.site)
	const newCopy = "the copy offered again\r\n"
	offerArticle(t, f.conn, f.reader, ringID(3), ihaveArticle(ringID(3), "local.carried", f.date, "", newCopy), 235)
	if body, found := f.retrieve(3); !found || body != newCopy {
		t.Errorf("newsreader got %q, %v for the article offered again; want %q", body, found, newCopy)
	}
	// The new copy goes after the records the metadata lost, which the ring
	// overwrites in its turn.
	if token := f.token(3); token.Position != 6*f.recordSize {
		t.Errorf("new copy filed at position %d; want %d, after the orphaned records", token.Position, 6*f.recordSize)
	}
	f.expectRetrievable(0, 1, 2)
	f.expectUnavailable(4, 5)
	log.expectNoRepeats(t)
}

// Metadata rolled back while the cycbuff and the queue kept later writes:
// articles 3 to 5 had numbers 4 to 6 in local.carried, and the metadata
// loses them. Filing continues, the next articles get numbers 4 to 6
// again, as the handbook documents, and every store stays usable through
// delivery, expiry and a restart.
func TestRecoveryReusesArticleNumbersAfterMetadataRollback(t *testing.T) {
	t.Parallel()
	f := newRecoveryFixture(t)
	f.file(0, 2)
	f.stop()
	before := f.copyStores()
	f.start()
	f.file(3, 5)
	if status := f.groupStatus(); status != "211 6 1 6 local.carried" {
		t.Fatalf("GROUP before the rollback = %q", status)
	}
	var numbered []string
	for n := 4; n <= 6; n++ {
		numbered = append(numbered, f.articleAt(n))
	}
	f.stop()
	f.restoreMetadata(before)

	log := f.recordLog()
	f.start()
	if status := f.groupStatus(); status != "211 3 1 3 local.carried" {
		t.Fatalf("GROUP after the rollback = %q; want the numbers from before", status)
	}
	f.file(6, 8)
	if status := f.groupStatus(); status != "211 6 1 6 local.carried" {
		t.Fatalf("GROUP after filing = %q", status)
	}
	for n := 4; n <= 6; n++ {
		reused := f.articleAt(n)
		t.Logf("local.carried article %d named %s before the rollback and %s after it", n, numbered[n-4], reused)
		if reused != ringID(n+2) || reused == numbered[n-4] {
			t.Errorf("local.carried %d = %s; want the new article %s", n, reused, ringID(n+2))
		}
	}
	f.expectRetrievable(0, 1, 2, 6, 7, 8)
	f.expectDelivered(0, 1, 2, 6, 7, 8)
	controlTestCommand(t, f.binary, f.site, true, "storage", "expire")
	f.expectReferenced(0, 2)
	f.expectReferenced(6, 8)
	f.stop()
	f.start()
	f.file(9, 9)
	f.expectRetrievable(0, 1, 2, 6, 7, 8, 9)
	f.expectDelivered(9)
	log.expectNoRepeats(t)
}

// Metabuf state older than the cycbuffs: the ring (small 4, large 6,
// medium 3 articles) files articles 0 to 2 in small, and the metadata is
// copied. Article 3 completes small's turn and 4 and 5 go to large; then
// the metadata is rolled back to the copy, whose metabuf state still names
// small. The stale row hands off safely: small has no room left in its
// turn, so the next filing starts a new turn in large after the records the
// metadata lost, and the ring goes on in list order. No article the
// metadata knows becomes unavailable. A clean stop reserves nothing, so
// no reservation is lost either.
func TestRecoveryResumesFilingWithMetabufStateOlderThanCycbuffs(t *testing.T) {
	t.Parallel()
	f := newRingFixture(t)
	f.enableDownstreamAndReader()
	f.file(0, 2)
	f.stop()
	before := f.copyStores()
	f.start()
	f.file(3, 5)
	f.expectPlaces(3, ringPlace{"small", 3}, ringPlace{"large", 0}, ringPlace{"large", 1})
	f.stop()
	f.restoreMetadata(before)

	log := f.recordLog()
	f.start()
	f.file(6, 14)
	f.expectPlaces(6, slices.Concat(turnPlaces("large", 2, 7), turnPlaces("medium", 0, 2))...)
	known := slices.Concat(span(0, 2), span(6, 14))
	f.expectRetrievable(known...)
	controlTestCommand(t, f.binary, f.site, true, "storage", "expire")
	f.expectHorizon(0)
	f.expectRetrievable(known...)
	log.expectNoRepeats(t)
}

// Metabuf state newer than the cycbuffs: as above, but the cycbuffs lose
// the records of articles 3 to 5 while the metadata keeps them and its
// metabuf state names large. The state agrees with large's write position,
// so filing goes on in large's turn and the ring goes on in list order.
// Articles 3 to 5 are unavailable, as any history row whose body was lost;
// expiry clears them as damaged and leaves the ring horizon alone. No other
// article becomes unavailable.
func TestRecoveryResumesFilingWithMetabufStateNewerThanCycbuffs(t *testing.T) {
	t.Parallel()
	f := newRingFixture(t)
	f.enableDownstreamAndReader()
	f.file(0, 2)
	f.stop()
	before := f.copyStores()
	f.start()
	f.file(3, 5)
	f.stop()
	f.restoreCycbuffRecords(before, "small", "large", "medium")

	log := f.recordLog()
	f.start()
	f.file(6, 12)
	f.expectPlaces(6, slices.Concat(turnPlaces("large", 2, 5), turnPlaces("medium", 0, 2))...)
	known := slices.Concat(span(0, 2), span(6, 12))
	f.expectRetrievable(known...)
	f.expectUnavailable(3, 4, 5)
	controlTestCommand(t, f.binary, f.site, true, "storage", "expire")
	f.expectCleared(3, 4, 5)
	f.expectHorizon(0)
	f.expectRetrievable(known...)
	log.expectNoRepeats(t)
}
