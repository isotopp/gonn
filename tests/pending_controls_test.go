package tests

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"gonn/internal/metadata"
	"gonn/internal/queue"
)

// Pending newgroup and rmgroup control messages live in metadata.sqlite
// (T-05 of the security review): many of them leave groups.yaml alone, a
// newer one for the same group replaces the older, the list is bounded,
// and an old groups.yaml with a pending list moves it on start.

// controlSite is a running daemon with an inbound feed and a downstream
// peer that wants local.admin, whose log the test reads.
type controlSite struct {
	t      *testing.T
	binary string
	site   string
	log    *daemonLog
	stop   func()
}

func startControlSite(t *testing.T, prepare func(site string)) *controlSite {
	t.Helper()
	s := &controlSite{t: t, binary: buildControlTestBinary(t), site: shortControlTestDir(t), log: &daemonLog{}}
	initControlTestSite(t, s.binary, s.site)
	if prepare != nil {
		prepare(s.site)
	}
	s.start()
	t.Cleanup(func() { s.stopDaemon() })
	configureIHAVEPeer(t, s.binary, s.site)
	if !strings.Contains(s.command("operator", "group", "list"), "local.admin\t") {
		s.command("operator", "group", "add", "local.admin")
	}
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-password\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s.command("peer", "outbound", "set", "down", "127.0.0.1:1", "down-login", "--password-file", secret)
	runSubscriptionCLI(t, s.binary, s.site, true, "limit", "down", "local.admin")
	runSubscriptionCLI(t, s.binary, s.site, true, "request", "down", "local.admin")
	return s
}

func (s *controlSite) start() {
	s.t.Helper()
	process, stopped := startLoggedControlTestProcess(s.t, s.binary, s.site, io.MultiWriter(os.Stderr, s.log))
	s.stop = func() {
		_ = process.Signal(syscall.SIGTERM)
		select {
		case err := <-stopped:
			if err != nil {
				s.t.Errorf("stop gonn: %v", err)
			}
		case <-time.After(daemonGuard()):
			_ = process.Kill()
			<-stopped
			s.t.Error("daemon did not stop")
		}
	}
}

func (s *controlSite) stopDaemon() {
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
}

func (s *controlSite) command(args ...string) string {
	s.t.Helper()
	return controlTestCommand(s.t, s.binary, s.site, true, args...)
}

func (s *controlSite) pending(args ...string) string {
	s.t.Helper()
	return s.command(append([]string{"operator", "controlmsg", "list"}, args...)...)
}

// feed offers control messages in local.admin, each expecting 235.
func (s *controlSite) feed(controls map[string]string, order []string) {
	s.t.Helper()
	conn, reader := dialIHAVEPeer(s.t, s.binary, s.site)
	defer conn.Close()
	for _, id := range order {
		// A feed of hundreds of controls takes longer than one guard;
		// each control gets its own.
		if err := conn.SetDeadline(time.Now().Add(daemonGuard())); err != nil {
			s.t.Fatal(err)
		}
		raw := ihaveArticle(id, "local.admin", time.Now(), "Approved: admin@example.net\r\nControl: "+controls[id]+"\r\n", "control\r\n")
		offerArticle(s.t, conn, reader, id, raw, 235)
	}
	sendNNTPCommand(s.t, conn, reader, "QUIT", 205)
}

func (s *controlSite) groupFile() (string, time.Time) {
	s.t.Helper()
	path := filepath.Join(s.site, "groups.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		s.t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		s.t.Fatal(err)
	}
	return string(data), info.ModTime()
}

// queuedFor returns the Message-IDs queued for the downstream peer, once
// the daemon has stopped.
func (s *controlSite) queuedFor() []string {
	s.t.Helper()
	peerQueue, err := queue.Open(s.t.Context(), filepath.Join(s.site, "peers", "down", "outbound.sqlite"))
	if err != nil {
		s.t.Fatal(err)
	}
	defer peerQueue.Close()
	entries, err := peerQueue.Newest(s.t.Context(), time.Now().Add(-time.Hour), 1000)
	if err != nil {
		s.t.Fatal(err)
	}
	var ids []string
	for _, entry := range entries {
		ids = append(ids, entry.MessageID)
	}
	return ids
}

func numberedControls(prefix, command string, n int) (map[string]string, []string) {
	controls := make(map[string]string, n)
	var order []string
	for i := range n {
		id := fmt.Sprintf("<%s%d@example.net>", prefix, i)
		controls[id] = fmt.Sprintf("%s local.%s%d", command, prefix, i)
		order = append(order, id)
	}
	return controls, order
}

func TestManyPendingControlsLeaveTheGroupFileAlone(t *testing.T) {
	t.Parallel()
	s := startControlSite(t, nil)
	before, modified := s.groupFile()

	controls, order := numberedControls("new", "newgroup", 200)
	s.feed(controls, order)
	listed := s.pending()
	lines := strings.Split(strings.TrimSuffix(listed, "\n"), "\n")
	if lines[0] != "pending: 200 of at most 10000" || len(lines) != 201 {
		t.Fatalf("listed %d lines, starting %q", len(lines), lines[0])
	}
	for i, id := range order {
		if want := id + "\tnewgroup local.new" + fmt.Sprint(i); lines[i+1] != want {
			t.Fatalf("line %d = %q, want %q", i+1, lines[i+1], want)
		}
	}
	after, afterModified := s.groupFile()
	if after != before || !afterModified.Equal(modified) {
		t.Fatalf("groups.yaml changed from\n%s\nto\n%s", before, after)
	}

	// A second newgroup for local.new0 replaces the first.
	s.feed(map[string]string{"<again@example.net>": "newgroup local.new0 moderated"}, []string{"<again@example.net>"})
	listed = s.pending()
	if !strings.HasPrefix(listed, "pending: 200 of at most 10000\n") || strings.Contains(listed, "<new0@example.net>") ||
		!strings.HasSuffix(listed, "<again@example.net>\tnewgroup local.new0 moderated\n") {
		t.Fatalf("after a replacement:\n%s", listed)
	}
	if limited := s.pending("--limit", "2"); limited != "pending: 200 of at most 10000, listing the oldest 2\n"+
		"<new1@example.net>\tnewgroup local.new1\n<new2@example.net>\tnewgroup local.new2\n" {
		t.Fatalf("list --limit 2:\n%s", limited)
	}
	controlTestCommand(t, s.binary, s.site, false, "operator", "controlmsg", "list", "--limit", "0")
	if after, _ := s.groupFile(); after != before {
		t.Fatalf("groups.yaml changed:\n%s", after)
	}
}

func TestFullPendingListFilesAndRelaysControls(t *testing.T) {
	t.Parallel()
	setDaemonEnv(t, "GONN_MAX_PENDING_CONTROLS", "3")
	s := startControlSite(t, nil)
	if lines := waitLogLines(t, s.log, "INFO runtime settings"); len(lines) != 1 || !strings.Contains(lines[0], "max-pending-controls=3") {
		t.Fatalf("want max-pending-controls=3 in the runtime settings, got:\n%s", strings.Join(lines, "\n"))
	}
	controls, order := numberedControls("flood", "newgroup", 8)
	s.feed(controls, order)
	want := "pending: 3 of at most 3\n" +
		"<flood0@example.net>\tnewgroup local.flood0\n" +
		"<flood1@example.net>\tnewgroup local.flood1\n" +
		"<flood2@example.net>\tnewgroup local.flood2\n"
	if listed := s.pending(); listed != want {
		t.Fatalf("listed:\n%s", listed)
	}
	// Five controls found the list full within a minute: one warning.
	if lines := waitLogLines(t, s.log, "pending control list full"); len(lines) != 1 ||
		!strings.Contains(lines[0], "WARN") || !strings.Contains(lines[0], "limit=3") {
		t.Fatalf("want one warning, got:\n%s", strings.Join(s.log.lines(), "\n"))
	}
	s.stopDaemon()

	// Every control was filed and queued for the downstream peer.
	history, err := metadata.Open(t.Context(), filepath.Join(s.site, "storage", "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer history.Close()
	for _, id := range order {
		if known, err := history.Known(t.Context(), id); err != nil || !known {
			t.Fatalf("%s not filed: %v, %v", id, known, err)
		}
	}
	queued := s.queuedFor()
	slices.Sort(queued)
	sorted := slices.Clone(order)
	slices.Sort(sorted)
	if !slices.Equal(queued, sorted) {
		t.Fatalf("queued for the downstream: %v, want %v", queued, sorted)
	}
}

const oldGroupFile = `groups:
    - name: local.admin
      moderated: false
    - name: local.old
      moderated: false
pending:
    - message-id: <create@example.net>
      command: newgroup
      group: local.review
      moderated: true
    - message-id: <ignore@example.net>
      command: newgroup
      group: local.ignored
    - message-id: <remove@example.net>
      command: rmgroup
      group: local.old
`

func TestOldGroupFileMovesItsPendingListOnStart(t *testing.T) {
	t.Parallel()
	s := startControlSite(t, func(site string) {
		if err := os.WriteFile(filepath.Join(site, "groups.yaml"), []byte(oldGroupFile), 0600); err != nil {
			t.Fatal(err)
		}
	})
	const want = "pending: 3 of at most 10000\n" +
		"<create@example.net>\tnewgroup local.review moderated\n" +
		"<ignore@example.net>\tnewgroup local.ignored\n" +
		"<remove@example.net>\trmgroup local.old\n"
	if listed := s.pending(); listed != want {
		t.Fatalf("listed after the upgrade:\n%s", listed)
	}
	moved, _ := s.groupFile()
	if strings.Contains(moved, "pending") || !strings.Contains(moved, "local.old") {
		t.Fatalf("groups.yaml after the upgrade:\n%s", moved)
	}
	if n := len(waitLogLines(t, s.log, "moved pending control messages")); n != 1 {
		t.Fatalf("%d move messages logged, want 1", n)
	}

	// A restart moves nothing again.
	s.stopDaemon()
	s.start()
	if listed := s.pending(); listed != want {
		t.Fatalf("listed after a restart:\n%s", listed)
	}
	if again, _ := s.groupFile(); again != moved || s.log.count("moved pending control messages") != 1 {
		t.Fatalf("restart moved again:\n%s", again)
	}

	s.command("operator", "controlmsg", "approve", "<create@example.net>")
	s.command("operator", "controlmsg", "ignore", "<ignore@example.net>")
	s.command("operator", "controlmsg", "approve", "<remove@example.net>")
	if listed := s.pending(); listed != "pending: 0 of at most 10000\n" {
		t.Fatalf("listed after review:\n%s", listed)
	}
	if groups := s.command("operator", "group", "list"); groups != "local.admin\tunmoderated\nlocal.review\tmoderated\n" {
		t.Fatalf("catalogue after review:\n%s", groups)
	}

	// A groups.yaml given a pending list again is moved again on reload,
	// not refused.
	if err := os.WriteFile(filepath.Join(s.site, "groups.yaml"), []byte(oldGroupFile), 0600); err != nil {
		t.Fatal(err)
	}
	s.command("reload")
	if listed := s.pending(); listed != want {
		t.Fatalf("listed after a reload:\n%s", listed)
	}
	if reloaded, _ := s.groupFile(); strings.Contains(reloaded, "pending") {
		t.Fatalf("groups.yaml after the reload:\n%s", reloaded)
	}
}
