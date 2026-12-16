package tests

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// What gonn does on a full disk (US-06 of the article-store epic): it takes no
// articles until there is space, needs no restart, and can be stopped. The disk
// is full in two ways: less than 10 MB are free, or a write finds no space and
// is held. The fault hooks make both.

// newFullDiskSite is the admission site without the free-space check, which
// would pause admission before the article store does.
func newFullDiskSite(t *testing.T) *syncRoundSite {
	t.Helper()
	setDaemonEnv(t, "GONN_MIN_FREE", "0")
	return newAdmissionSite(t)
}

// heldArticle is an article whose filing waits for space.
type heldArticle struct {
	id, raw string
	reply   chan string // the reply, or the error of reading it
}

// hold lets the writes of the article store find no space, and sends an
// article, which then waits. It returns when gonn has noticed.
func (s *syncRoundSite) hold(id string) heldArticle {
	s.t.Helper()
	conn, reader := dialIHAVEPeer(s.t, s.binary, s.site)
	s.t.Cleanup(func() { _ = conn.Close() })
	h := heldArticle{id: id, raw: ihaveArticle(id, "local.carried", time.Now(), "", "waits for space\r\n"), reply: make(chan string, 1)}
	setFaults(s.t, s.site, "write articles ENOSPC")
	sendNNTPCommand(s.t, conn, reader, "IHAVE "+id, 335)
	writeArticle(s.t, conn, h.raw)
	go h.read(reader)
	waitAdmission(s.t, s, "disk_full")
	return h
}

func (h heldArticle) read(reader *bufio.Reader) {
	line, err := reader.ReadString('\n')
	if err != nil {
		line = "read error: " + err.Error()
	}
	h.reply <- line
}

func TestDiskFullDefersArticlesUntilThereIsSpace(t *testing.T) {
	t.Parallel()
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprintf("held %v", held), func(t *testing.T) {
			t.Parallel()
			s := newFullDiskSite(t)
			expectAdmission(t, s, "running")
			conn, reader := dialIHAVEPeer(t, s.binary, s.site)
			defer conn.Close()
			news, read := s.newsreader()
			defer news.Close()
			for run := range 2 {
				var waiting heldArticle
				if held {
					waiting = s.hold(fmt.Sprintf("<held-%d@example.net>", run))
				} else {
					setFaults(t, s.site, "space articles 0")
					waitAdmission(t, s, "disk_full")
				}
				expectAdmission(t, s, "disk_full", "reason: out of space: article store", "no space left on device")

				// Offers and posts are put off without an attempt to file.
				id := fmt.Sprintf("<full-%d@example.net>", run)
				sendNNTPCommand(t, conn, reader, "IHAVE "+id, 436)
				sendNNTPCommand(t, conn, reader, "CHECK "+id, 431)
				awaitReply(t, startPost(t, news, read, readerPostText(fmt.Sprintf("<post-full-%d@submit.example.net>", run), "", "refused")), "441")
				browseLines(t, news, read, "ARTICLE "+warmUp, "220")
				if out := s.control("storage", "expire"); !strings.HasPrefix(out, "cleared ") {
					t.Fatalf("storage expire: %s", out)
				}
				s.waitRounds(3)
				if held {
					expectNoReply(t, waiting.reply, time.Millisecond)
				}
				expectLogged(t, s, "WARN admission state changed state=disk_full", run+1)
				expectLogged(t, s, "INFO admission state changed state=running", run)

				setFaults(t, s.site)
				waitAdmission(t, s, "running")
				if held {
					awaitReply(t, waiting.reply, "235")
					expectRetrievable(t, s, waiting.id)
				}
				offerArticle(t, conn, reader, id, ihaveArticle(id, "local.carried", time.Now(), "", "filed once there is space\r\n"), 235)
				expectLogged(t, s, "INFO admission state changed state=running", run+1)
			}
			if line := s.admission(); line != "running" {
				t.Fatalf("admission: %s; want running without failed stores", line)
			}
			expectLogged(t, s, "sync failed", 0)
		})
	}
}

// What waits for space gets the error when the disk fails.
func TestAHeldArticleIsDeferredWhenTheDiskFails(t *testing.T) {
	t.Parallel()
	s := newFullDiskSite(t)
	held := s.hold("<held@example.net>")
	setFaults(t, s.site, "write articles EIO")
	awaitReply(t, held.reply, "436")
	waitAdmission(t, s, "failed")
	setFaults(t, s.site)
	expectAdmission(t, s, "failed", "reason: article store failed", "failed: articles (", "injected EIO")
	expectLogged(t, s, "ERROR admission state changed state=failed", 1)
}

// gonn stops in every state in its usual time, also while filings wait, and
// nothing that it has acknowledged is lost.
func TestStopWhileTheDiskIsFullOrFails(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		state string
		lines []string // of the fault file
	}{
		{"disk_full", []string{"write articles ENOSPC"}},
		{"disk_full", []string{"space articles 0"}},
		{"failed", []string{"write articles EIO"}},
		{"failed", []string{"sync articles fail"}},
		{"failed", []string{"sync metadata fail"}},
	} {
		t.Run(c.lines[0], func(t *testing.T) {
			t.Parallel()
			s := newFullDiskSite(t)

			// Peers feed until the disk is full, so it fills up at any moment of
			// a filing.
			acknowledged := s.feedUntilFull(4, func() {
				time.Sleep(50 * time.Millisecond)
				setFaults(t, s.site, c.lines...)
				if c.lines[0] == "sync metadata fail" {
					s.control("group", "add", "local.fails-the-sync")
				}
				waitAdmission(t, s, c.state)
			})

			began := time.Now()
			s.stop()
			if took := time.Since(began); took > daemonWait(3*time.Second) {
				t.Errorf("gonn took %v to stop", took)
			}
			ids := acknowledged()
			setFaults(t, s.site)
			s.start()
			expectAdmission(t, s, "running")
			news, read := s.newsreader()
			defer news.Close()
			for _, id := range ids {
				browseResponse(t, news, read, "STAT "+id, "223")
			}
			if len(ids) < 10 {
				t.Errorf("only %d articles were acknowledged", len(ids))
			}
			s.feed("after-restart", 1, 0, 0, "admitted again\r\n")
		})
	}
}

// feedUntilFull feeds articles on some connections while fill fills the disk.
// The function it returns waits for the end of the feeds, and returns the IDs of
// the articles that gonn has accepted.
func (s *syncRoundSite) feedUntilFull(connections int, fill func()) (acknowledged func() []string) {
	s.t.Helper()
	var mu sync.Mutex
	var ids []string
	accept := func(id string) {
		mu.Lock()
		defer mu.Unlock()
		ids = append(ids, id)
	}
	var feeding sync.WaitGroup
	for c := range connections {
		conn, reader := dialIHAVEPeer(s.t, s.binary, s.site)
		s.t.Cleanup(func() { _ = conn.Close() })
		feeding.Go(func() {
			for n := 0; ; n++ {
				id := fmt.Sprintf("<feed-%d-%d@example.net>", c, n)
				if reply := feedOne(conn, reader, id); strings.HasPrefix(reply, "235 ") {
					accept(id)
				} else {
					return
				}
			}
		})
	}
	fill()
	return func() []string {
		feeding.Wait()
		return ids
	}
}

// feedOne offers and sends an article, and returns the last reply, empty if the
// connection has ended.
func feedOne(conn net.Conn, reader *bufio.Reader, id string) string {
	_, _ = fmt.Fprintf(conn, "IHAVE %s\r\n", id)
	line, _ := reader.ReadString('\n')
	if !strings.HasPrefix(line, "335 ") {
		return line
	}
	_, _ = fmt.Fprint(conn, ihaveArticle(id, "local.carried", time.Now(), "", "fed\r\n"), ".\r\n")
	line, _ = reader.ReadString('\n')
	return line
}

// gonn also stops while a reader's post waits for space, and a command for that
// post. A start needs some space too. Without it gonn waits, says so, and can be
// stopped.
func TestStopAndStartOnAFullDisk(t *testing.T) {
	t.Parallel()
	s := newFullDiskSite(t)
	setFaults(t, s.site, "write articles ENOSPC")
	const post = "<held-post@submit.example.net>"
	news, read := s.newsreader()
	defer news.Close()
	reply := startPost(t, news, read, readerPostText(post, "", "waits for space"))
	waitAdmission(t, s, "disk_full")
	reload := exec.Command(s.binary, "--site", s.site, "reload")
	if err := reload.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(daemonWait(200 * time.Millisecond)) // Nothing shows that it waits.
	expectNoReply(t, reply, time.Millisecond)
	s.stop()
	_ = reload.Wait()
	if line := <-reply; strings.HasPrefix(line, "240 ") {
		t.Errorf("a post that was not stored got %q", line)
	}

	const waits = "WARN start waits for space to open the article store"
	begin := func() (*exec.Cmd, *bufio.Reader) {
		s.log = &daemonLog{}
		cmd := exec.Command(s.binary, "--site", s.site, "serve")
		cmd.Env = daemonEnviron(t)
		cmd.Stderr = io.MultiWriter(os.Stderr, s.log)
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill() })
		return cmd, bufio.NewReader(out)
	}
	stop := func(cmd *exec.Cmd) {
		t.Helper()
		began := time.Now()
		_ = cmd.Process.Signal(syscall.SIGTERM)
		if err := cmd.Wait(); err != nil {
			t.Errorf("stop: %v", err)
		}
		if took := time.Since(began); took > daemonWait(3*time.Second) {
			t.Errorf("gonn took %v to stop", took)
		}
	}

	cmd, _ := begin()
	waitLogLines(t, s.log, waits)
	stop(cmd)

	cmd, out := begin()
	waitLogLines(t, s.log, waits)
	setFaults(t, s.site)
	if line, _ := out.ReadString('\n'); line != "gonn ready\n" {
		t.Fatalf("expected readiness, got %q", line)
	}
	expectLogged(t, s, waits, 1)
	expectLogged(t, s, "INFO start goes on, the article store has space again", 1)
	expectRetrievable(t, s, warmUp)
	stop(cmd)
}
