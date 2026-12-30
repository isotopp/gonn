package tests

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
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

// holdFiling lets the writes of the article store find no space while file files
// an article, and returns when its filing is held. The channel gets what file
// returns: the last reply, after there is space. Use a short sync interval.
//
// Another write can be held first, such as the sync of the article before. The
// article is then rightly deferred, with 436 or 441. So this waits until nothing
// is left to write, and starts again if the article is deferred all the same.
func holdFiling(t *testing.T, site string, file func() string) <-chan string {
	t.Helper()
	stats := func(name string) string {
		ctx, cancel := context.WithTimeout(t.Context(), daemonGuard())
		defer cancel()
		return statsLine(t, socketStats(t, ctx, site), name)
	}
	rounds := func() int {
		n, err := strconv.Atoi(stats("sync rounds"))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	waitState := func(state string, reply <-chan string) (line string, answered bool) {
		waitUntil(t, "admission state "+state, func() (bool, any) {
			select {
			case line = <-reply:
				answered = true
				return true, line
			default:
			}
			admission := stats("admission")
			return isState(admission, state), admission
		})
		return line, answered
	}
	for range 20 {
		for began := rounds(); rounds() < began+2; {
			time.Sleep(10 * time.Millisecond)
		}
		setFaults(t, site, "write articles ENOSPC")
		reply := make(chan string, 1)
		go func() { reply <- file() }()
		line, answered := waitState("disk_full", reply)
		if !answered {
			select {
			case line = <-reply:
			case <-time.After(daemonWait(300 * time.Millisecond)):
				return reply
			}
		}
		if !strings.HasPrefix(line, "436 ") && !strings.HasPrefix(line, "441 ") {
			t.Fatalf("an article on a full disk got %q", line)
		}
		setFaults(t, site)
		waitState("running", nil)
	}
	t.Fatal("no filing was held")
	return nil
}

// heldArticle is an article whose filing waits for space.
type heldArticle struct {
	id    string
	reply <-chan string
}

// hold is holdFiling for an article of a peer.
func (s *syncRoundSite) hold(id string) heldArticle {
	s.t.Helper()
	conn, reader := dialIHAVEPeer(s.t, s.binary, s.site)
	s.t.Cleanup(func() { _ = conn.Close() })
	return heldArticle{id, holdFiling(s.t, s.site, func() string { return feedOne(conn, reader, id) })}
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

// Some filesystems find out only at the sync that there is no space. That is no
// failure of the article store either, and needs no restart.
func TestSyncWithoutSpaceWaitsForIt(t *testing.T) {
	t.Parallel()
	s := newFullDiskSite(t)
	setFaults(t, s.site, "sync articles fail ENOSPC")
	s.change(t, "articles", "unsynced")
	waitAdmission(t, s, "disk_full")
	expectRetrievable(t, s, warmUp)
	setFaults(t, s.site)
	waitAdmission(t, s, "running")
	conn, reader := dialIHAVEPeer(t, s.binary, s.site)
	defer conn.Close()
	const id = "<space-again@example.net>"
	offerArticle(t, conn, reader, id, ihaveArticle(id, "local.carried", time.Now(), "", "filed\r\n"), 235)
	news, read := s.newsreader()
	defer news.Close()
	awaitReply(t, startPost(t, news, read, readerPostText("<synced-again@submit.example.net>", "", "confirmed after a sync")), "240")
	expectLogged(t, s, "ERROR", 0)
}

// A command that has to wait for an article gives up while that article waits
// for space, and says why. Nothing else waits for either. A held peer article
// is inside its buffer's gate, a held post also inside the post lock.
func TestCommandsGiveUpWhileAFilingIsHeld(t *testing.T) {
	t.Parallel()
	const noSpace = "article store: no space left on device"
	for _, c := range []struct {
		name, refused string
		commands      [][]string
	}{
		{"article", "buffer default is unchanged", [][]string{{"storage", "buffer", "drain", "default"}, {"storage", "buffer", "retire", "default"}}},
		{"post", "nothing was changed", [][]string{{"reload"}, {"group", "add", "local.other"}, {"reader", "disable", "reader-fixture"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := newFullDiskSite(t)
			s.control("storage", "buffer", "add", "other", "--size", "64MiB")
			s.control("storage", "sync")
			s.control("storage", "buffer", "retire", "other")
			news, read := s.newsreader()
			defer news.Close()
			var held <-chan string
			want := "235"
			if c.name == "article" {
				held = s.hold("<held@example.net>").reply
			} else {
				want = "240"
				poster, replies := s.newsreader()
				defer poster.Close()
				held = holdFiling(t, s.site, func() string {
					return postOne(poster, replies, readerPostText("<held-post@submit.example.net>", "", "waits for space"))
				})
			}

			// The filing is held until the end, so what ends has not waited for it.
			// The limits only guard against a hang.
			ctx, cancel := context.WithTimeout(t.Context(), daemonGuard())
			defer cancel()
			var commands sync.WaitGroup
			for _, command := range c.commands {
				commands.Go(func() {
					out, err := exec.CommandContext(ctx, s.binary, append([]string{"--site", s.site}, command...)...).CombinedOutput()
					if ctx.Err() != nil {
						t.Errorf("%q did not give up while the filing was held", command)
					} else if err == nil || !strings.Contains(string(out), c.refused) || !strings.HasSuffix(string(out), noSpace+"\n") {
						t.Errorf("%q: %v\n%s", command, err, out)
					}
				})
			}
			for range 10 {
				browseLines(t, news, read, "ARTICLE "+warmUp, "220")
				s.control("stats")
			}
			awaitReply(t, startPost(t, news, read, readerPostText("<meanwhile@submit.example.net>", "", "refused")), "441")
			s.control("storage", "buffer", "list")
			s.waitRounds(2)
			commands.Wait()
			s.control("storage", "buffer", "remove", "other")
			expectNoReply(t, held, time.Millisecond)

			setFaults(t, s.site)
			awaitReply(t, held, want)
			waitAdmission(t, s, "running")
			s.control("reload")
			if out := s.control("storage", "buffer", "drain", "default"); !strings.HasPrefix(out, "expired ") {
				t.Errorf("drain with space: %q", out)
			}
		})
	}
}

// Articles that are queued for a peer are delivered while the disk is full, also
// if not even the queue can be written. Then each is offered once all the same,
// and leaves the queue when there is space.
func TestDeliveryOnAFullDisk(t *testing.T) {
	t.Parallel()
	for name, faults := range map[string][]string{
		"a few MB free": {"space articles 5000000"},
		"nothing free":  {"space articles 0", "write articles ENOSPC", "write metadata ENOSPC", "write queue:down ENOSPC"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newFullDiskSite(t)
			conn, reader := dialIHAVEPeer(t, s.binary, s.site)
			defer conn.Close()
			var ids []string
			for n := range 20 {
				ids = append(ids, fmt.Sprintf("<queued-%d@example.net>", n))
				if line := feedOne(conn, reader, ids[n]); !strings.HasPrefix(line, "235 ") {
					t.Fatal(line)
				}
			}
			setFaults(t, s.site, faults...)
			waitAdmission(t, s, "disk_full")
			s.control("peer", "resume", "down", "outbound")
			offered := map[string]int{}
			for len(offered) < len(ids)+1 { // And the one from the setup.
				event := s.downstream.receive(t)
				if event.kind != "article" {
					t.Fatalf("%+v", event)
				}
				offered[event.id]++
			}
			if len(faults) == 1 {
				// No write is held, so this works, and makes room.
				if out := s.control("storage", "buffer", "drain", "default"); out != "expired 21 article(s) in buffer default\n" {
					t.Errorf("drain with a few MB free: %q", out)
				}
			} else {
				time.Sleep(2500 * time.Millisecond) // A failed delivery starts again after 2 s.
				if line := s.admission(); !isState(line, "disk_full") {
					t.Errorf("admission: %s", line)
				}
			}
			setFaults(t, s.site)
			waitDownstreamQueueEmpty(t, s.site)
			select {
			case event := <-s.downstream.events:
				t.Errorf("offered again: %+v", event)
			default:
			}
			for id, n := range offered {
				if n != 1 {
					t.Errorf("%s was offered %d times", id, n)
				}
			}
			waitAdmission(t, s, "running")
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
			t.Logf("%d articles were acknowledged", len(ids))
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
				// Enough articles come without taking the CPUs of other tests.
				time.Sleep(time.Millisecond)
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

// postOne is feedOne for a reader's post.
func postOne(conn net.Conn, reader *bufio.Reader, raw string) string {
	_, _ = fmt.Fprint(conn, "POST\r\n")
	line, _ := reader.ReadString('\n')
	if !strings.HasPrefix(line, "340 ") {
		return line
	}
	_, _ = fmt.Fprint(conn, raw, ".\r\n")
	line, _ = reader.ReadString('\n')
	return line
}

// gonn also stops while a reader's post waits for space, and a command for that
// post. A start needs some space too. Without it gonn waits, says so, and can be
// stopped.
func TestStopAndStartOnAFullDisk(t *testing.T) {
	t.Parallel()
	s := newFullDiskSite(t)
	const post = "<held-post@submit.example.net>"
	news, read := s.newsreader()
	defer news.Close()
	reply := holdFiling(t, s.site, func() string {
		return postOne(news, read, readerPostText(post, "", "waits for space"))
	})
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
