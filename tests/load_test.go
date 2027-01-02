package tests

import (
	"bufio"
	"debug/buildinfo"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/disksync"
	"github.com/isotopp/gonn/internal/site"
)

// TestTransitLoad streams articles into a real daemon over TLS and reports
// the accepted rate. It runs only when GONN_LOAD_ARTICLES is set, for example:
//
//	GONN_LOAD_ARTICLES=20000 GONN_LOAD_CONNS=4 go test -mod=vendor -run TestTransitLoad -v ./tests
//
// The daemon inherits the environment, so GONN_* runtime settings apply.
// GONN_LOAD_BODY sets the body size in bytes (default 2048), and
// GONN_LOAD_BUFFER the cycbuff size (default 1GiB). A smaller buffer makes the
// spool wrap during the run.
//
// By default the Message-IDs count up, all articles are in one group, and the
// history is empty, which is the cheapest case for the article store. These
// settings make it a site's:
//
//   - GONN_LOAD_RANDOM_IDS=1 makes the Message-IDs random.
//   - GONN_LOAD_GROUPS spreads the articles over that many groups, unevenly.
//   - GONN_LOAD_PREFILL names a site made by tests/prefill, a copy of which
//     is used. The original does not change.
//
// GONN_LOAD_UNKNOWN=1 names groups that the site does not carry, so that all
// articles go to the group junk. GONN_LOAD_GROUPS is then the number of names.
// Only TestTransitLoad has it, since nothing in junk is relayed.
//
// GONN_LOAD_JUNK=1 switches junk on for articles of carried groups, as it is on
// a new site. The sites here come without it.
//
// GONN_LOAD_TRIES=1 keeps one gonn spam rule try after the other running beside the
// load, over all stored articles. Only TestTransitLoad has it.
//
// GONN_LOAD_TEXT=1 gives each article a text, a subject and a sender of its
// own, as real articles have. Without it all are alike, so that the spam filter
// has a hit for almost every one.
//
// GONN_LOAD_RULES adds that many rules of the spam filter, for the subject, the
// sender, the body and the addresses in it by turns. None of them fits.
//
// GONN_LOAD_ADMINS keeps that many browsers with the overview of the web admin interface
// open beside the load. Only TestTransitLoad has it.
//
// GONN_LOAD_SECONDS ends the feed after that time, also if not all articles
// were sent.
//
// GONN_LOAD_READERS lets that many users of the web newsreader read beside
// the load, like people in a hurry (webPerson.read). GONN_LOAD_GREEDY adds
// users who each keep GONN_LOAD_AT_ONCE (default 100) requests for a large
// menu running. Both are 0 by default. The run should then take half a minute
// or more, or the readers hardly get to read.
//
// GONN_LOAD_BINARY names the gonn binary to measure, instead of one built from
// this tree. tests/load-compare.sh uses it to compare revisions.
func TestTransitLoad(t *testing.T) {
	articles := loadSetting(t, "GONN_LOAD_ARTICLES", 0)
	if articles == 0 {
		t.Skip("set GONN_LOAD_ARTICLES to run the transit load test")
	}
	transitLoad(t, articles, webLoadSettings(t))
}

// loadResult is what a load measured.
type loadResult struct {
	// rate is in articles a second.
	rate float64
	// use is that of the daemon under test during the load.
	use processUse
	// calls are the requests to the web newsreader.
	calls      webCalls
	loadBefore string
}

// transitLoad is the measurement of TestTransitLoad.
func transitLoad(t *testing.T, articles int, beside webLoad) loadResult {
	t.Helper()
	binary := loadBinary(t)
	site, pid, stop := startLoadSite(t, binary)
	defer stop()
	prepareLoadStorage(t, binary, site)
	readers := newWebReaders(t, binary, site, beside)
	var watch func() processUse
	stopTries, stopAdmins := func() int { return 0 }, func() int { return 0 }
	_, rate := feedLoad(t, binary, site, articles, beside.threads, func() {
		watch = watchProcess(t, pid)
		readers.start()
		if loadSetting(t, "GONN_LOAD_TRIES", 0) != 0 {
			stopTries = startTries(t, binary, site)
		}
		if n := loadSetting(t, "GONN_LOAD_ADMINS", 0); n > 0 {
			stopAdmins = startAdmins(t, binary, site, n)
		}
	})
	result := loadResult{rate: rate, use: watch()}
	result.report(t)
	if looked := stopTries(); looked > 0 {
		t.Logf("the tries of a rule looked at %d articles", looked)
	}
	if answers := stopAdmins(); answers > 0 {
		t.Logf("the web admin interface gave %d answers", answers)
	}
	result.calls = readers.stop()
	return result
}

func (r loadResult) report(t *testing.T) {
	t.Helper()
	t.Logf("the daemon used %.1f s of CPU time and at most %d MB of memory", r.use.cpu.Seconds(), r.use.memory/1e6)
}

// TestRelayLoad feeds one daemon and measures how fast it forwards the
// articles to a second gonn daemon, until that has accepted the last one. It
// reports the rate at which the first daemon accepts them meanwhile, the time
// until the second has them all, and the CPU time of the first. It runs only
// when GONN_LOAD_ARTICLES is set, and takes the same settings as
// TestTransitLoad; a prefilled history is copied to both daemons.
// GONN_LOAD_RTT adds a round-trip delay in milliseconds
// between the two daemons, to model a wide-area link. GONN_LOAD_OUTBOUND_CONNS
// sets the agreed number of connections between them.
func TestRelayLoad(t *testing.T) {
	articles := loadSetting(t, "GONN_LOAD_ARTICLES", 0)
	if articles == 0 {
		t.Skip("set GONN_LOAD_ARTICLES to run the relay load test")
	}
	relayLoad(t, articles, webLoadSettings(t))
}

// relayLoad is the measurement of TestRelayLoad. The users of the web
// newsreader are on the daemon that forwards.
func relayLoad(t *testing.T, articles int, beside webLoad) loadResult {
	t.Helper()
	binary := loadBinary(t)
	siteDir, pid, stop := startLoadSite(t, binary)
	defer stop()
	prepareLoadStorage(t, binary, siteDir)

	relay := shortControlTestDir(t)
	initLoadSite(t, binary, relay, os.Getenv("GONN_LOAD_PREFILL"))
	cfg, err := site.Read(relay)
	if err != nil {
		t.Fatal(err)
	}
	cfg.PathIdentity = "relay"
	saveSite(t, relay, cfg)
	stopRelay := sync.OnceFunc(startControlTestDaemon(t, binary, relay))
	defer stopRelay()
	configureIHAVEPeer(t, binary, relay)
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-outbound\n"), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, relay, true, "peer", "inbound", "set", "origin", "remote-login", "--password-file", secret)
	addLoadGroups(t, binary, relay)
	prepareLoadStorage(t, binary, relay)

	address := transitTestAddress(t, controlTestCommand(t, binary, relay, true, "stats"), "NNTP implicit TLS")
	if rtt := loadSetting(t, "GONN_LOAD_RTT", 0); rtt > 0 {
		address = startDelayProxy(t, address, time.Duration(rtt)*time.Millisecond/2)
	}
	options := []string{"--tls-ca", filepath.Join(relay, "tls", "cert.pem")}
	if connections := loadSetting(t, "GONN_LOAD_OUTBOUND_CONNS", 0); connections > 0 {
		options = append(options, "--connections", strconv.Itoa(connections))
	}
	setDownstream(t, binary, siteDir, address, options...)
	subscribeDownstream(t, binary, siteDir)
	readers := newWebReaders(t, binary, siteDir, beside)

	var watch func() processUse
	var feeding time.Time
	ids, _ := feedLoad(t, binary, siteDir, articles, beside.threads, func() {
		watch = watchProcess(t, pid)
		readers.start()
		feeding = time.Now()
	})
	fed := time.Since(feeding)
	// The relay's own count says when it has everything. It has no peer to
	// count a queue for, so asking it costs little. A loop of its own rather
	// than waitUntil, as this time is the measurement and its guard is the
	// load's size. The readers' posts are relayed too, and must not stand in
	// for articles of the feed.
	for {
		has := int(socketCounters(t, t.Context(), relay).Articles.Accepted)
		want := len(ids) + readers.posted()
		if has >= want {
			break
		}
		if time.Since(feeding) > daemonWait(10*time.Minute) {
			t.Fatalf("the relay has only %d of %d articles", has, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
	elapsed := time.Since(feeding)
	result := loadResult{rate: float64(len(ids)) / elapsed.Seconds(), use: watch()}
	t.Logf("relayed %d articles in %v (feed finished after %v): %.0f articles/s",
		len(ids), elapsed.Round(time.Millisecond), fed.Round(time.Millisecond), result.rate)
	result.report(t)
	result.calls = readers.stop()

	// The relay must know every article of the feed, not merely as many.
	conn, reader := dialIHAVEPeer(t, binary, relay)
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(daemonWait(time.Minute))); err != nil {
		t.Fatal(err)
	}
	writeStreamingTestCommands(t, conn, "MODE STREAM\r\n")
	expectNNTPResponse(t, reader, 203)
	go func() {
		out := bufio.NewWriter(conn)
		for _, id := range ids {
			_, _ = out.WriteString("CHECK " + id + "\r\n")
		}
		_ = out.Flush()
	}()
	missing := 0
	for range ids {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(line, "438 ") {
			missing++
		}
	}
	if missing != 0 {
		t.Fatalf("%d of %d articles did not reach the relay", missing, len(ids))
	}
	for name, dir := range map[string]string{"origin": siteDir, "relay": relay} {
		stats := controlTestCommand(t, binary, dir, true, "stats")
		_, counters, _ := strings.Cut(stats, "uptime: ")
		t.Logf("%s counters:\nuptime: %s", name, counters)
	}
	return result
}

// loadBinary returns the gonn binary to measure: GONN_LOAD_BINARY, or one
// built from this tree. It must sync to disk as a release build does.
func loadBinary(t *testing.T) string {
	t.Helper()
	binary := os.Getenv("GONN_LOAD_BINARY")
	if binary == "" {
		binary = buildControlTestBinary(t)
	}
	info, err := buildinfo.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	for _, setting := range info.Settings {
		if setting.Key == "-tags" && slices.Contains(strings.Split(setting.Value, ","), disksync.Tag) {
			t.Fatalf("%s does not sync to disk: measure without the build tag %s", binary, disksync.Tag)
		}
	}
	return binary
}

// startLoadSite starts a daemon on a new site as the load settings
// describe it, with the peer of configureIHAVEPeer.
func startLoadSite(t *testing.T, binary string) (site string, pid int, stop func()) {
	t.Helper()
	site = shortControlTestDir(t)
	initLoadSite(t, binary, site, os.Getenv("GONN_LOAD_PREFILL"))
	process, stopped := startControlTestProcess(t, binary, site)
	stop = sync.OnceFunc(func() { stopControlTestProcess(t, process, stopped) })
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, site)
	addLoadGroups(t, binary, site)
	return site, process.Pid, stop
}

// initLoadSite makes site a new site: a copy of the site prefilled, or an
// empty one if prefilled is "". Where the file system can clone files, the
// copy takes no time and shares their blocks until the daemon changes them.
//
// The daemon does not check a prefilled database at its start: with 10
// million entries that takes many seconds, and more than a test waits for a
// daemon on a slow machine. The check would also have read the database into
// memory, so that is done here, or the first articles would wait for the disk.
func initLoadSite(t *testing.T, binary, site, prefilled string) {
	t.Helper()
	if prefilled == "" {
		initControlTestSite(t, binary, site)
		return
	}
	flags := []string{"-R"}
	switch runtime.GOOS {
	case "darwin":
		flags = []string{"-Rc"}
	case "linux":
		flags = []string{"-R", "--reflink=auto"}
	}
	if output, err := exec.Command("cp", append(flags, prefilled+"/.", site)...).CombinedOutput(); err != nil {
		t.Fatalf("copy the prefilled site: %v\n%s", err, output)
	}
	configureEphemeralTransit(t, site)
	setDaemonEnv(t, "GONN_METADATA_CHECK_AT_START", "false")
	err := filepath.WalkDir(filepath.Join(site, "storage"), func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || strings.HasSuffix(path, ".cycbuff") {
			return err
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()
		_, err = io.Copy(io.Discard, file)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// addLoadGroups adds the groups of loadArticles, with one command however
// many there are.
func addLoadGroups(t *testing.T, binary, site string) {
	t.Helper()
	groups := loadSetting(t, "GONN_LOAD_GROUPS", 0)
	if groups == 0 || loadSetting(t, "GONN_LOAD_UNKNOWN", 0) != 0 {
		controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
		return
	}
	var lines strings.Builder
	for i := range groups {
		fmt.Fprintf(&lines, "add %s\n", loadGroup(i))
	}
	groupApplyCommand(t, binary, site, lines.String(), true)
}

func loadGroup(i int) string { return fmt.Sprintf("local.load.g%d", i) }

// loadArticle is the Message-ID and the group of one article of the load.
type loadArticle struct{ id, group string }

// loadArticles returns n articles, the same in every run. With groups 0 all
// go to local.carried. Otherwise a few groups take most of them: the first
// tenth gets almost half.
func loadArticles(n, groups int, randomIDs bool) []loadArticle {
	// Another seed than that of tests/prefill, so no ID is in its history.
	random := rand.New(rand.NewPCG(2, 2))
	articles := make([]loadArticle, n)
	for i := range articles {
		a := loadArticle{id: fmt.Sprintf("<load-%d@example.net>", i), group: "local.carried"}
		if randomIDs {
			a.id = fmt.Sprintf("<%016x.%08x@news%d.example.net>", random.Uint64(), random.Uint32(), i%97)
		}
		if groups > 0 {
			f := random.Float64()
			a.group = loadGroup(int(f * f * f * float64(groups)))
		}
		articles[i] = a
	}
	return articles
}

// The load settings change which articles are sent, and only when set.
func TestLoadArticles(t *testing.T) {
	t.Parallel()
	for i, a := range loadArticles(100, 0, false) {
		if want := (loadArticle{fmt.Sprintf("<load-%d@example.net>", i), "local.carried"}); a != want {
			t.Fatalf("default article %d = %v, want %v", i, a, want)
		}
	}
	const n, groups = 20000, 500
	articles := loadArticles(n, groups, true)
	ids, perGroup := map[string]bool{}, map[string]int{}
	for _, a := range articles {
		ids[a.id] = true
		perGroup[a.group]++
	}
	if len(ids) != n {
		t.Errorf("%d different Message-IDs in %d articles", len(ids), n)
	}
	busiest, known := 0, 0
	for i := range groups {
		known += perGroup[loadGroup(i)]
		if i < groups/10 {
			busiest += perGroup[loadGroup(i)]
		}
	}
	if known != n {
		t.Errorf("%d articles are in none of the %d groups", n-known, groups)
	}
	if busiest < n*4/10 || busiest > n*5/10 || len(perGroup) < groups*9/10 {
		t.Errorf("the first tenth of the groups got %d of %d articles, and %d groups got any", busiest, n, len(perGroup))
	}
}

// A daemon on a copy of a prefilled site knows the history that
// tests/prefill wrote.
func TestPrefilledSite(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	root, err := moduleRoot()
	if err != nil {
		t.Fatal(err)
	}
	prefilled := filepath.Join(t.TempDir(), "site")
	prefill := exec.Command("go", "run", "./tests/prefill", "-gonn", binary, "-site", prefilled, "-entries", "2000")
	prefill.Dir = root
	output, err := prefill.CombinedOutput()
	if err != nil {
		t.Fatalf("prefill: %v\n%s", err, output)
	}
	known := regexp.MustCompile(`<[^<>]+>`).FindAllString(string(output), -1)
	if len(known) != 2 {
		t.Fatalf("prefill did not name its oldest and newest Message-ID: %s", output)
	}

	site := shortControlTestDir(t)
	initLoadSite(t, binary, site, prefilled)
	stop := startControlTestDaemon(t, binary, site)
	defer stop()
	configureIHAVEPeer(t, binary, site)
	conn, reader := dialIHAVEPeer(t, binary, site)
	defer conn.Close()
	for _, id := range known {
		sendNNTPCommand(t, conn, reader, "IHAVE "+id, 435)
	}
	sendNNTPCommand(t, conn, reader, "IHAVE <new@example.net>", 335)
}

func prepareLoadStorage(t *testing.T, binary, site string) {
	t.Helper()
	size := os.Getenv("GONN_LOAD_BUFFER")
	if size == "" {
		size = "1GiB"
	}
	controlTestCommand(t, binary, site, true, "storage", "buffer", "add", "load", "--size", size)
	controlTestCommand(t, binary, site, true, "storage", "rule", "set", "all", "--groups", "*", "--to", "load")
	if n := loadSetting(t, "GONN_LOAD_RULES", 0); n > 0 {
		// As a file, since n commands that each change it would raise the peak of the memory.
		var rules strings.Builder
		rules.WriteString("rules:\n")
		for i := range n {
			field := []string{"subject", "from", "body", "url"}[i%4]
			fmt.Fprintf(&rules, "  - {name: load-%d, field: %s, pattern: 'casino%d|roulette-?%d', action: report}\n", i, field, i, i)
		}
		if err := os.WriteFile(filepath.Join(site, "spam-rules.yaml"), []byte(rules.String()), 0600); err != nil {
			t.Fatal(err)
		}
		controlTestCommand(t, binary, site, true, "reload")
	}
	junk := loadSetting(t, "GONN_LOAD_UNKNOWN", 0) != 0 || loadSetting(t, "GONN_LOAD_JUNK", 0) != 0
	if junk {
		controlTestCommand(t, binary, site, true, "storage", "buffer", "add", "junk", "--size", size)
	}
	controlTestCommand(t, binary, site, true, "storage", "sync")
	if junk {
		controlTestCommand(t, binary, site, true, "config", "set", "articles.junk", "true")
	}
}

// feedLoad streams the articles over GONN_LOAD_CONNS connections, calling
// begin just before the first. It reports the accepted rate and returns it
// with the Message-IDs, which are fewer if GONN_LOAD_SECONDS ended the feed.
// With threads, the articles answer each other as loadThreads says.
func feedLoad(t *testing.T, binary, site string, articles int, threads bool, begin func()) (ids []string, rate float64) {
	t.Helper()
	conns := loadSetting(t, "GONN_LOAD_CONNS", 1)
	bodySize := loadSetting(t, "GONN_LOAD_BODY", 2048)
	seconds := loadSetting(t, "GONN_LOAD_SECONDS", 0)
	body := strings.Repeat(strings.Repeat("x", 70)+"\r\n", max(1, bodySize/72))
	now := time.Now()
	type stream struct {
		wire strings.Builder
		// starts are the offsets of the articles in wire.
		starts []int
	}
	streams := make([]stream, conns)
	ids = make([]string, articles)
	for i := range streams {
		// Growing step by step takes several times the memory.
		streams[i].wire.Grow((articles/conns + 1) * (len(body) + 500))
	}
	var thread loadThreads
	unknown := loadSetting(t, "GONN_LOAD_UNKNOWN", 0) != 0
	texts := loadSetting(t, "GONN_LOAD_TEXT", 0) != 0
	random := rand.New(rand.NewPCG(3, 3))
	for i, a := range loadArticles(articles, loadSetting(t, "GONN_LOAD_GROUPS", 0), loadSetting(t, "GONN_LOAD_RANDOM_IDS", 0) != 0) {
		ids[i] = a.id
		if unknown {
			a.group = "unknown." + a.group
		}
		s := &streams[i%conns]
		s.starts = append(s.starts, s.wire.Len())
		raw := ihaveArticle(a.id, a.group, now, "", body)
		if texts {
			raw = loadText(random, ihaveArticle(a.id, a.group, now, "", ""), len(body))
		}
		if threads {
			raw = thread.add(a, raw)
		}
		s.wire.WriteString(streamingTestArticle(a.id, raw))
	}
	type result struct {
		accepted int
		other    map[string]int
		finished time.Duration
	}
	results := make([]result, conns)
	var ready, start sync.WaitGroup
	start.Add(1)
	var done sync.WaitGroup
	var began time.Time
	var cut atomic.Bool
	for i := range conns {
		conn, reader := dialIHAVEPeer(t, binary, site)
		defer conn.Close()
		if err := conn.SetDeadline(time.Time{}); err != nil {
			t.Fatal(err)
		}
		writeStreamingTestCommands(t, conn, "MODE STREAM\r\n")
		expectNNTPResponse(t, reader, 203)
		ready.Add(1)
		done.Go(func() {
			go func() {
				ready.Done()
				start.Wait()
				out := bufio.NewWriterSize(conn, 256<<10)
				wire := streams[i].wire.String()
				if seconds > 0 {
					for n, at := range streams[i].starts {
						if time.Since(began) > time.Duration(seconds)*time.Second {
							break
						}
						end := len(wire)
						if n+1 < len(streams[i].starts) {
							end = streams[i].starts[n+1]
						}
						_, _ = out.WriteString(wire[at:end])
					}
					wire = "QUIT\r\n"
				}
				if _, err := out.WriteString(wire); err == nil {
					_ = out.Flush()
				}
			}()
			results[i].other = make(map[string]int)
			for range streams[i].starts {
				line, err := reader.ReadString('\n')
				if err != nil {
					t.Errorf("connection %d: %v after %d replies", i, err, results[i].accepted)
					return
				}
				if strings.HasPrefix(line, "239 ") {
					results[i].accepted++
				} else if strings.HasPrefix(line, "205 ") { // the answer to QUIT
					cut.Store(true)
					break
				} else {
					results[i].other[line[:3]]++
				}
			}
			results[i].finished = time.Since(began)
		})
	}
	ready.Wait()
	begin()
	began = time.Now()
	start.Done()
	done.Wait()
	elapsed := time.Since(began)

	accepted := 0
	var finished []string
	for i, r := range results {
		accepted += r.accepted
		finished = append(finished, r.finished.Round(time.Millisecond).String())
		if len(r.other) != 0 {
			t.Errorf("connection %d: unexpected replies %v", i, r.other)
		}
	}
	rate = float64(accepted) / elapsed.Seconds()
	t.Logf("%d of %d articles accepted over %d connections in %v: %.0f articles/s, %.1f MB/s",
		accepted, articles, conns, elapsed.Round(time.Millisecond), rate, rate*float64(len(body))/1e6)
	t.Logf("connections finished after %s", strings.Join(finished, ", "))
	if accepted != articles && !cut.Load() {
		t.Fatalf("accepted %d of %d articles", accepted, articles)
	}
	if cut.Load() {
		var sent []string
		for i, id := range ids {
			if i/conns < results[i%conns].accepted {
				sent = append(sent, id)
			}
		}
		ids = sent
	}
	return ids, rate
}

// loadText gives an article without a body about size bytes of text, in lines
// of random words, and a subject and a sender of its own.
func loadText(random *rand.Rand, head string, size int) string {
	const letters = "etaoinshrdlucmfwypvbgk"
	word := func(b []byte) []byte {
		for range 2 + random.IntN(8) {
			b = append(b, letters[random.IntN(len(letters))])
		}
		return b
	}
	subject := word(append(word(nil), ' '))
	head = strings.Replace(head, "Subject: Fixture", "Subject: "+string(subject), 1)
	head = strings.Replace(head, "<poster@", "<"+string(word(nil))+"@", 1)
	b := append(make([]byte, 0, len(head)+size+100), head...)
	for line := len(b); len(b) < len(head)+size; {
		b = word(b)
		if len(b)-line > 60 {
			b = append(b, "\r\n"...)
			line = len(b)
		} else {
			b = append(b, ' ')
		}
	}
	return string(append(b, "\r\n"...))
}

func loadSetting(t *testing.T, name string, fallback int) int {
	t.Helper()
	value, set := os.LookupEnv(name)
	if !set {
		return fallback
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 {
		t.Fatalf("%s must be a non-negative integer, not %q", name, value)
	}
	return n
}

// startDelayProxy forwards TCP connections to target, delaying the bytes in
// each direction by delay without limiting throughput.
func startDelayProxy(t *testing.T, target string, delay time.Duration) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			server, err := net.Dial("tcp", target)
			if err != nil {
				_ = client.Close()
				continue
			}
			go delayCopy(server, client, delay)
			go delayCopy(client, server, delay)
		}
	}()
	return listener.Addr().String()
}

func delayCopy(to, from net.Conn, delay time.Duration) {
	type chunk struct {
		due  time.Time
		data []byte
	}
	chunks := make(chan chunk, 1<<14)
	go func() {
		defer close(chunks)
		for {
			buf := make([]byte, 32<<10)
			n, err := from.Read(buf)
			if n > 0 {
				chunks <- chunk{due: time.Now().Add(delay), data: buf[:n]}
			}
			if err != nil {
				return
			}
		}
	}()
	for c := range chunks {
		// Pacing: the proxy delays each chunk by the simulated latency.
		time.Sleep(time.Until(c.due))
		if _, err := to.Write(c.data); err != nil {
			break
		}
	}
	_ = to.Close()
	_, _ = io.Copy(io.Discard, from)
}
