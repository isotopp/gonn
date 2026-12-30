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
)

// Pending newgroup and rmgroup control messages live in metadata.sqlite
// (T-05 of the security review): many of them leave groups.yaml alone, a
// newer one for the same group replaces the older, the list is bounded,
// and an old groups.yaml with a pending list is refused.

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
	return startControlSiteWith(t, buildControlTestBinary(t), prepare)
}

func startControlSiteWith(t *testing.T, binary string, prepare func(site string)) *controlSite {
	t.Helper()
	s := &controlSite{t: t, binary: binary, site: shortControlTestDir(t), log: &daemonLog{}}
	initControlTestSite(t, s.binary, s.site)
	if prepare != nil {
		prepare(s.site)
	}
	s.start()
	t.Cleanup(func() { s.stopDaemon() })
	configureIHAVEPeer(t, s.binary, s.site)
	if !strings.Contains(s.command("group", "list"), "local.admin\t") {
		s.command("group", "add", "local.admin")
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
	return s.command(append([]string{"group", "control", "list"}, args...)...)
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
		if want := id + "\tnewgroup local.new" + fmt.Sprint(i) + "\tunsigned"; lines[i+1] != want {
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
		!strings.HasSuffix(listed, "<again@example.net>\tnewgroup local.new0 moderated\tunsigned\n") {
		t.Fatalf("after a replacement:\n%s", listed)
	}
	if limited := s.pending("--limit", "2"); limited != "pending: 200 of at most 10000, listing the first 2\n"+
		"<new1@example.net>\tnewgroup local.new1\tunsigned\n<new2@example.net>\tnewgroup local.new2\tunsigned\n" {
		t.Fatalf("list --limit 2:\n%s", limited)
	}
	controlTestCommand(t, s.binary, s.site, false, "group", "control", "list", "--limit", "0")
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
		"<flood0@example.net>\tnewgroup local.flood0\tunsigned\n" +
		"<flood1@example.net>\tnewgroup local.flood1\tunsigned\n" +
		"<flood2@example.net>\tnewgroup local.flood2\tunsigned\n"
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
	history := openArticles(t, s.site)
	for _, id := range order {
		if known, err := history.Known(t.Context(), id); err != nil || !known {
			t.Fatalf("%s not filed: %v, %v", id, known, err)
		}
	}
	queued := queuedIDs(t, peerQueuePath(s.site, "down"))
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

// gonn refuses an old groups.yaml at start and on reload, and neither drops what
// it lists nor changes the review list.
func TestOldGroupFileWithAPendingListIsRefused(t *testing.T) {
	t.Parallel()
	s := startControlSite(t, nil)
	if err := os.WriteFile(filepath.Join(s.site, "groups.yaml"), []byte(oldGroupFile), 0600); err != nil {
		t.Fatal(err)
	}
	refused := func(args ...string) {
		t.Helper()
		output := controlTestCommand(t, s.binary, s.site, false, args...)
		if !strings.Contains(output, "groups.yaml: ") || !strings.Contains(output, "under pending:") {
			t.Errorf("gonn %s:\n%s", strings.Join(args, " "), output)
		}
		if file, _ := s.groupFile(); file != oldGroupFile {
			t.Fatalf("groups.yaml after gonn %s:\n%s", strings.Join(args, " "), file)
		}
	}
	refused("reload")
	refused("group", "add", "local.new")
	if listed := s.pending(); listed != "pending: 0 of at most 10000\n" {
		t.Errorf("listed:\n%s", listed)
	}
	s.stopDaemon()
	refused("serve")
}
