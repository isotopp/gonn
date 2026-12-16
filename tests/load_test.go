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
	"sync"
	"testing"
	"time"

	"gonn/internal/queue"
	"gonn/internal/site"
	"gonn/internal/sitefile"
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
func TestTransitLoad(t *testing.T) {
	articles := loadSetting(t, "GONN_LOAD_ARTICLES", 0)
	if articles == 0 {
		t.Skip("set GONN_LOAD_ARTICLES to run the transit load test")
	}
	binary, site, stop := startStreamingTestSite(t)
	defer stop()
	prepareLoadStorage(t, binary, site)
	feedLoad(t, binary, site, articles)
}

// TestRelayLoad feeds one daemon and measures how fast it forwards the
// articles to a second gonn daemon over its outbound queue. It runs only
// when GONN_LOAD_ARTICLES is set, and takes the same settings as
// TestTransitLoad. GONN_LOAD_RTT adds a round-trip delay in milliseconds
// between the two daemons, to model a wide-area link. GONN_LOAD_OUTBOUND_CONNS
// sets the agreed number of connections between them.
func TestRelayLoad(t *testing.T) {
	articles := loadSetting(t, "GONN_LOAD_ARTICLES", 0)
	if articles == 0 {
		t.Skip("set GONN_LOAD_ARTICLES to run the relay load test")
	}
	binary, siteDir, stop := startStreamingTestSite(t)
	defer stop()
	prepareLoadStorage(t, binary, siteDir)

	relay := shortControlTestDir(t)
	initControlTestSite(t, binary, relay)
	cfg, err := site.Read(relay)
	if err != nil {
		t.Fatal(err)
	}
	cfg.PathIdentity = "relay"
	if err := sitefile.ReplaceYAML(sitefile.Path(relay, site.File), cfg); err != nil {
		t.Fatal(err)
	}
	stopRelay := sync.OnceFunc(startControlTestDaemon(t, binary, relay))
	defer stopRelay()
	configureIHAVEPeer(t, binary, relay)
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-outbound\n"), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, relay, true, "peer", "inbound", "set", "origin", "remote-login", "--password-file", secret)
	controlTestCommand(t, binary, relay, true, "group", "add", "local.carried")
	prepareLoadStorage(t, binary, relay)

	address := transitTestAddress(t, controlTestCommand(t, binary, relay, true, "stats"), "transit implicit TLS")
	if rtt := loadSetting(t, "GONN_LOAD_RTT", 0); rtt > 0 {
		address = startDelayProxy(t, address, time.Duration(rtt)*time.Millisecond/2)
	}
	options := []string{"--tls-ca", filepath.Join(relay, "tls", "cert.pem")}
	if connections := loadSetting(t, "GONN_LOAD_OUTBOUND_CONNS", 0); connections > 0 {
		options = append(options, "--connections", strconv.Itoa(connections))
	}
	setDownstream(t, binary, siteDir, address, options...)
	subscribeDownstream(t, binary, siteDir)

	began := time.Now()
	ids := feedLoad(t, binary, siteDir, articles)
	fed := time.Since(began)
	store, err := queue.Open(t.Context(), filepath.Join(siteDir, "peers", "down", "outbound.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	// A loop of its own rather than waitUntil: it polls every 5 ms, as the
	// drain time is the measurement, and its guard is the load's size.
	for {
		entries, err := store.Newest(t.Context(), time.Time{}, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) == 0 {
			break
		}
		if time.Since(began) > daemonWait(10*time.Minute) {
			t.Fatal("outbound queue did not drain")
		}
		time.Sleep(5 * time.Millisecond)
	}
	elapsed := time.Since(began)
	t.Logf("relayed %d articles in %v (feed finished after %v): %.0f articles/s",
		articles, elapsed.Round(time.Millisecond), fed.Round(time.Millisecond), float64(articles)/elapsed.Seconds())

	// Every article must have reached the relay, not merely left the queue.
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
}

func prepareLoadStorage(t *testing.T, binary, site string) {
	t.Helper()
	size := os.Getenv("GONN_LOAD_BUFFER")
	if size == "" {
		size = "1GiB"
	}
	controlTestCommand(t, binary, site, true, "storage", "buffer", "add", "load", "--size", size)
	controlTestCommand(t, binary, site, true, "storage", "rule", "set", "all", "--groups", "*", "--to", "load")
	controlTestCommand(t, binary, site, true, "storage", "sync")
}

// feedLoad streams the articles over GONN_LOAD_CONNS connections, reports
// the accepted rate, and returns the Message-IDs.
func feedLoad(t *testing.T, binary, site string, articles int) []string {
	t.Helper()
	conns := loadSetting(t, "GONN_LOAD_CONNS", 1)
	bodySize := loadSetting(t, "GONN_LOAD_BODY", 2048)
	body := strings.Repeat(strings.Repeat("x", 70)+"\r\n", max(1, bodySize/72))
	now := time.Now()
	type stream struct {
		wire  strings.Builder
		count int
	}
	streams := make([]stream, conns)
	ids := make([]string, articles)
	for i := range articles {
		id := fmt.Sprintf("<load-%d@example.net>", i)
		ids[i] = id
		s := &streams[i%conns]
		s.wire.WriteString(streamingTestArticle(id, ihaveArticle(id, "local.carried", now, "", body)))
		s.count++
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
				if _, err := out.WriteString(streams[i].wire.String()); err == nil {
					_ = out.Flush()
				}
			}()
			results[i].other = make(map[string]int)
			for range streams[i].count {
				line, err := reader.ReadString('\n')
				if err != nil {
					t.Errorf("connection %d: %v after %d replies", i, err, results[i].accepted)
					return
				}
				if strings.HasPrefix(line, "239 ") {
					results[i].accepted++
				} else {
					results[i].other[line[:3]]++
				}
			}
			results[i].finished = time.Since(began)
		})
	}
	ready.Wait()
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
	rate := float64(accepted) / elapsed.Seconds()
	t.Logf("%d of %d articles accepted over %d connections in %v: %.0f articles/s, %.1f MB/s",
		accepted, articles, conns, elapsed.Round(time.Millisecond), rate, rate*float64(len(body))/1e6)
	t.Logf("connections finished after %s", strings.Join(finished, ", "))
	if accepted != articles {
		t.Fatalf("accepted %d of %d articles", accepted, articles)
	}
	return ids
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
