package tests

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// A process crash loses nothing acknowledged: gonn answers 235, 239 and 240
// only after the article's writes reached the kernel, and the kernel keeps
// them when the process dies. The test turns periodic syncs off, so the
// survivors sit in the page cache rather than on disk. An OS crash is not
// covered here. The test kills gonn during the feed, and again during the
// delivery of what it had queued.
func TestSIGKILLLosesNoAcknowledgedArticle(t *testing.T) {
	t.Parallel()
	setDaemonEnv(t, "GONN_SYNC_INTERVAL", "1h")
	setDaemonEnv(t, "GONN_SYNC_BYTES", "1GiB")
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	var history sync.Map
	fixture := newDownstreamWireFixture(t, false, func(f downstreamFixture, conn net.Conn, reader *bufio.Reader) {
		f.has = &history
		f.serveIHAVE(conn, reader, nil)
	})

	process, stopped := startControlTestProcess(t, binary, site)
	kill := sync.OnceFunc(func() { killDaemon(t, process, stopped) })
	t.Cleanup(kill)
	control := func(args ...string) string { return controlTestCommand(t, binary, site, true, args...) }
	configureIHAVEPeer(t, binary, site)
	control("config", "set", "path-identity", "submit.example.net")
	control("group", "add", "local.carried")
	control("config", "set", "reader.enabled", "true")
	password := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(password, []byte("fixture-reader\n"), 0600); err != nil {
		t.Fatal(err)
	}
	control("reader", "add", "reader-fixture", "--groups", "local.carried", "--password-file", password)
	setDownstream(t, binary, site, fixture.address, "--tls-ca", fixture.ca)
	subscribeDownstream(t, binary, site)
	control("peer", "pause", "down", "outbound")

	const posted = "<reader-before-kill@submit.example.net>"
	conn, read := connectReaderFixture(t, site, transitTestAddress(t, control("stats"), "NNTP implicit TLS"), false)
	readerFixtureAuth(t, conn, read, "reader-fixture", "fixture-reader", 281)
	browseResponse(t, conn, read, "POST", "340")
	sendIHAVEBody(t, conn, read, "From: reader@example.net\r\nSubject: Reader post\r\n"+
		"Message-ID: "+posted+"\r\nNewsgroups: local.carried\r\n\r\nposted before the kill\r\n", 240)
	browseResponse(t, conn, read, "STAT "+posted, "223")
	conn.Close()

	// The feeder streams until the connection breaks; the test kills the
	// daemon once killAfter articles are acknowledged, with more in flight.
	const feedLimit = 5000
	const killAfter = 200
	acked := feedUntilKilled(t, binary, site, feedLimit, killAfter, kill)
	if len(acked) < killAfter || len(acked) >= feedLimit {
		t.Fatalf("feed acknowledged %d of %d articles; want the kill in the middle", len(acked), feedLimit)
	}
	t.Logf("%d articles acknowledged before SIGKILL", len(acked))
	acked = append(acked, posted)

	process, stopped = startControlTestProcess(t, binary, site)
	killAgain := sync.OnceFunc(func() { killDaemon(t, process, stopped) })
	t.Cleanup(killAgain)
	conn, read = connectReaderFixture(t, site, transitTestAddress(t, control("stats"), "NNTP implicit TLS"), false)
	defer conn.Close()
	readerFixtureAuth(t, conn, read, "reader-fixture", "fixture-reader", 281)
	xref := regexp.MustCompile(`^Xref: submit\.example\.net local\.carried:([0-9]+)$`)
	numbers := make(map[int]string, len(acked))
	for _, id := range acked {
		number := 0
		for _, line := range browseLines(t, conn, read, "HEAD "+id, "221") {
			if match := xref.FindStringSubmatch(line); match != nil {
				number, _ = strconv.Atoi(match[1])
			}
		}
		if number == 0 {
			t.Fatalf("acknowledged %s lost its group number after SIGKILL", id)
		}
		if other, taken := numbers[number]; taken {
			t.Fatalf("%s and %s share local.carried:%d after SIGKILL", id, other, number)
		}
		numbers[number] = id
	}
	browseResponse(t, conn, read, "GROUP local.carried", "211")

	status := control("peer", "status", "down")
	waiting := regexp.MustCompile(`outbound queue: ([0-9]+) waiting`).FindStringSubmatch(status)
	if waiting == nil {
		t.Fatalf("peer status lacks a waiting count: %q", status)
	}
	if count, _ := strconv.Atoi(waiting[1]); count < len(acked) {
		t.Fatalf("downstream queue holds %d after SIGKILL; want at least the %d acknowledged", count, len(acked))
	}

	control("peer", "resume", "down", "outbound")
	pending := make(map[string]bool, len(acked))
	for _, id := range acked {
		pending[id] = true
	}
	// The second kill comes during the delivery: most articles are still queued,
	// and no round has saved what the downstream has answered.
	killed, refused := false, 0
	for len(pending) > 0 {
		event := fixture.receive(t)
		switch {
		case event.kind == "article":
			delete(pending, event.id)
		case killed && event.kind == "offer":
			refused++
		case killed && event.err != nil: // Of a connection that the kill broke.
		default:
			t.Fatalf("unexpected downstream event after restart: %+v", event)
		}
		if !killed && len(acked)-len(pending) == killAfter/4 {
			killAgain()
			killed = true
			stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
			t.Cleanup(stop)
		}
	}
	// The queue also has articles that were filed but not acknowledged before the
	// first kill. There can be more than the fixture's channel holds.
	go func() {
		for {
			select {
			case <-fixture.events:
			case <-t.Context().Done():
				return
			}
		}
	}()
	waitDownstreamQueueEmpty(t, site)
	if refused == 0 {
		t.Error("the downstream was offered nothing again; want what it had answered before the kill")
	}
}

// feedUntilKilled streams up to limit articles to the daemon and calls kill
// once killAfter of them are acknowledged with 239, while the writer is
// still sending. It returns every Message-ID the daemon acknowledged before
// it died.
func feedUntilKilled(t *testing.T, binary, site string, limit, killAfter int, kill func()) []string {
	t.Helper()
	conn, reader := dialIHAVEPeer(t, binary, site)
	defer conn.Close()
	writeStreamingTestCommands(t, conn, "MODE STREAM\r\n")
	expectNNTPResponse(t, reader, 203)
	if err := conn.SetDeadline(time.Now().Add(daemonGuard())); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	var writer sync.WaitGroup
	writer.Go(func() {
		out := bufio.NewWriter(conn)
		for i := range limit {
			id := fmt.Sprintf("<crash-feed-%04d@example.net>", i)
			raw := ihaveArticle(id, "local.carried", now, "", fmt.Sprintf("article %d of the crash feed\r\n", i))
			if _, err := out.WriteString(streamingTestArticle(id, raw)); err != nil {
				return
			}
			if i%10 == 9 {
				if err := out.Flush(); err != nil {
					return
				}
			}
		}
		_ = out.Flush()
	})

	var acked []string
	var unexpected []string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			if len(acked) < killAfter {
				t.Errorf("feed broke after %d acknowledgements: %v", len(acked), err)
			}
			break
		}
		if id, ok := strings.CutPrefix(strings.TrimSuffix(line, "\r\n"), "239 "); ok {
			acked = append(acked, id)
		} else {
			unexpected = append(unexpected, line)
		}
		if len(acked) == killAfter {
			// Once the daemon is dead, only replies it sent before dying
			// remain to be read. Drain them with a short deadline instead
			// of waiting for the reset, which macOS can delay by seconds.
			kill()
			if err := conn.SetReadDeadline(time.Now().Add(daemonWait(500 * time.Millisecond))); err != nil {
				t.Fatal(err)
			}
		}
	}
	conn.Close()
	writer.Wait()
	if len(unexpected) != 0 {
		t.Fatalf("unexpected streaming replies: %q", unexpected)
	}
	return acked
}

// killDaemon sends SIGKILL and checks that the daemon died of it.
func killDaemon(t *testing.T, process *os.Process, stopped <-chan error) {
	t.Helper()
	if err := process.Kill(); err != nil {
		t.Errorf("kill daemon: %v", err)
	}
	select {
	case err := <-stopped:
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Errorf("daemon exit = %v; want SIGKILL", err)
			return
		}
		status, ok := exit.Sys().(syscall.WaitStatus)
		if !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
			t.Errorf("daemon exit = %v; want SIGKILL", err)
		}
	case <-time.After(daemonGuard()):
		t.Error("killed daemon did not exit")
	}
}
