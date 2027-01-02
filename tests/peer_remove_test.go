package tests

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/site"
)

// gonn peer remove takes the peer out of the registry, ends its sessions,
// discards its waiting work and moves its directory to peers/.removed/
// (decision 3 of the operator interface, as revised on 2026-12-14). The queue
// is in the storage directory, and no data is below peers/.
func TestPeerRemoveDiscardsWaitingWorkAndMovesThePeerAside(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, site)
	configureBidirectionalInbound(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
	// Port 9 on loopback takes no connection, so the work stays waiting
	// while the delivery worker retries.
	setDownstream(t, binary, site, "127.0.0.1:9")
	subscribeDownstream(t, binary, site)

	up, upReader := dialIHAVEPeer(t, binary, site)
	defer up.Close()
	for _, id := range []string{"<first-for-removal@example.net>", "<second-for-removal@example.net>"} {
		offerArticle(t, up, upReader, id, ihaveArticle(id, "local.carried", time.Now(), "", "fixture\r\n"), 235)
	}
	expectPeerFlowStatus(t, binary, site, "outbound queue: 2 waiting")
	queuePath := peerQueuePath(site, "down")
	for path, want := range map[string]os.FileMode{filepath.Dir(queuePath): 0700 | os.ModeDir, queuePath: 0700 | os.ModeDir} {
		if info, err := os.Lstat(path); err != nil || info.Mode() != want {
			t.Errorf("%s: %v, %v; want mode %v", path, info, err, want)
		}
	}
	segments := dataBelow(t, queuePath)
	if len(segments) != 1 {
		t.Fatalf("the queue has the files %v; want one segment", segments)
	}
	if info, err := os.Lstat(segments[0]); err != nil || info.Mode() != 0600 {
		t.Errorf("%s: %v, %v; want mode 0600", segments[0], info, err)
	}
	if found := dataBelow(t, filepath.Join(site, "peers")); len(found) != 0 {
		t.Errorf("data below peers/: %v", found)
	}
	controlTestCommand(t, binary, site, true, "config", "set", "metrics.address", "127.0.0.1:0")
	controlTestCommand(t, binary, site, true, "config", "set", "metrics.enabled", "true")
	metrics := "http://" + transitTestAddress(t, controlTestCommand(t, binary, site, true, "stats"), "metrics HTTP") + "/metrics"
	if got := httpGet(t, metrics); !strings.Contains(got, `gonn_outbound_connections{peer="down"} 0`+"\n") {
		t.Errorf("metrics lack the open connections of down:\n%s", got)
	}

	session, sessionReader := dialPeerFlowInbound(t, binary, site, 281)
	defer session.Close()
	out := controlTestCommand(t, binary, site, true, "peer", "remove", "down")
	if !strings.Contains(out, "discarded 2 waiting articles") {
		t.Fatalf("removal does not report the discarded work: %q", out)
	}

	if line, err := sessionReader.ReadString('\n'); !errors.Is(err, io.EOF) {
		t.Fatalf("the removed peer's session stayed open: %q, %v", line, err)
	}
	rejected, _ := dialPeerFlowInbound(t, binary, site, 481)
	rejected.Close()
	if list := controlTestCommand(t, binary, site, true, "peer", "list"); strings.Contains(list, "down") {
		t.Fatalf("peer list still shows the removed peer: %q", list)
	}
	controlTestCommand(t, binary, site, false, "peer", "status", "down")
	if got := httpGet(t, metrics); strings.Contains(got, `peer="down"`) {
		t.Errorf("metrics still have series of the removed peer:\n%s", got)
	}

	peerDir := filepath.Join(site, "peers", "down")
	if _, err := os.Lstat(peerDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("peers/down is still there: %v", err)
	}
	moved, err := filepath.Glob(filepath.Join(site, "peers", ".removed", "down-*"))
	if err != nil || len(moved) != 1 {
		t.Fatalf("want one peers/.removed/down-* directory, got %v (%v)", moved, err)
	}
	if !strings.Contains(out, moved[0]) {
		t.Errorf("output %q does not name %s", out, moved[0])
	}
	stamp := strings.TrimPrefix(filepath.Base(moved[0]), "down-")
	if _, err := time.Parse("20060102T150405Z", stamp); err != nil {
		t.Fatalf("moved directory %q does not end in a UTC time: %v", moved[0], err)
	}
	if _, err := os.Stat(filepath.Join(moved[0], "identity.yaml")); err != nil {
		t.Fatalf("the backup lacks identity.yaml: %v", err)
	}
	if found := dataBelow(t, site); !slices.Equal(found, []string{filepath.Join(site, "storage", "metadata.sqlite")}) {
		t.Fatalf("data after the removal: %v; want only metadata.sqlite", found)
	}
	if _, err := os.Lstat(queuePath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the queue's directory is still there: %v", err)
	}
	// The other peer is untouched.
	if _, err := os.Stat(filepath.Join(site, "peers", "upstream", "identity.yaml")); err != nil {
		t.Fatal(err)
	}

	// The name can be used again, with an empty queue, also after a reload.
	configureBidirectionalInbound(t, binary, site)
	setDownstream(t, binary, site, "127.0.0.1:9")
	controlTestCommand(t, binary, site, true, "reload")
	expectPeerFlowStatus(t, binary, site, "inbound: active", "outbound: active", "outbound queue: 0 waiting")
	again, _ := dialPeerFlowInbound(t, binary, site, 281)
	again.Close()

	// A queue that cannot be deleted does not stop the removal. The error
	// names it. Until it is gone, the name cannot be used for a new peer.
	if err := os.RemoveAll(moved[0]); err != nil { // Its name holds the second.
		t.Fatal(err)
	}
	subscribeDownstream(t, binary, site)
	const last = "<third-for-removal@example.net>"
	offerArticle(t, up, upReader, last, ihaveArticle(last, "local.carried", time.Now(), "", "fixture\r\n"), 235)
	expectPeerFlowStatus(t, binary, site, "outbound queue: 1 waiting")
	if os.Geteuid() == 0 {
		t.Skip("root can delete files from any directory")
	}
	if err := os.Chmod(queuePath, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(queuePath, 0700) })
	out = controlTestCommand(t, binary, site, false, "peer", "remove", "down")
	if !strings.Contains(out, `removed peer "down"`) || !strings.Contains(out, queuePath) {
		t.Errorf("the error does not say that the peer is removed and %s is left: %q", queuePath, out)
	}
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-outbound\n"), 0600); err != nil {
		t.Fatal(err)
	}
	out = controlTestCommand(t, binary, site, false, "peer", "outbound", "set", "down", "127.0.0.1:9", "remote-login", "--password-file", secret)
	if !strings.Contains(out, queuePath) {
		t.Errorf("the error does not name %s: %q", queuePath, out)
	}
	if _, err := os.Lstat(peerDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a removed or refused peer has a directory: %v", err)
	}
	if list := controlTestCommand(t, binary, site, true, "peer", "list"); strings.Contains(list, "down") {
		t.Errorf("peer list shows a removed or refused peer: %q", list)
	}
	if err := os.Chmod(queuePath, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(queuePath); err != nil {
		t.Fatal(err)
	}
	setDownstream(t, binary, site, "127.0.0.1:9")
	subscribeDownstream(t, binary, site)
	const after = "<after-the-refusal@example.net>"
	offerArticle(t, up, upReader, after, ihaveArticle(after, "local.carried", time.Now(), "", "fixture\r\n"), 235)
	expectPeerFlowStatus(t, binary, site, "outbound queue: 1 waiting")
}

// dataBelow returns the SQLite databases and the segments of queues below dir,
// sorted.
func dataBelow(t *testing.T, dir string) []string {
	t.Helper()
	var found []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && (filepath.Ext(path) == ".sqlite" || filepath.Ext(path) == ".segment") {
			found = append(found, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// A queue without a peer, left when somebody deletes the peer's directory,
// stays with a warning at the start. It is used again when the directory comes
// back, and discarded when a new peer gets the name.
func TestQueueWithoutAPeer(t *testing.T) {
	t.Parallel()
	s := newSyncRoundSite(t)
	waiting := s.feed("waiting", 2, 0, 0, "waits for its peer\r\n")
	s.stop()

	// The storage directory can be outside the site directory.
	storage := filepath.Join(shortControlTestDir(t), "data")
	if err := os.Rename(filepath.Join(s.site, "storage"), storage); err != nil {
		t.Fatal(err)
	}
	editSiteConfig(t, s.site, func(cfg *site.Config) { cfg.Paths.Storage = storage })
	queues := filepath.Join(storage, "queues")
	down, left := filepath.Join(queues, "down"), filepath.Join(queues, "left")
	if err := os.CopyFS(left, os.DirFS(down)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(queues, "Not-A-Peer"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(queues, "notes"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	peerDir, aside := filepath.Join(s.site, "peers", "down"), filepath.Join(t.TempDir(), "down")
	if err := os.Rename(peerDir, aside); err != nil {
		t.Fatal(err)
	}

	s.start()
	const warning = "WARN outbound queue without a peer"
	lines := waitLogged(t, s.log, warning, 2)
	if len(lines) != 2 || !strings.Contains(lines[0], down) || !strings.Contains(lines[1], left) {
		t.Errorf("want one warning each for %s and %s, got:\n%s", down, left, strings.Join(lines, "\n"))
	}

	// The peer comes back, and its queue is delivered.
	if err := os.Rename(aside, peerDir); err != nil {
		t.Fatal(err)
	}
	s.control("reload")
	expectPeerFlowStatus(t, s.binary, s.site, "outbound queue: 2 waiting")
	s.control("peer", "resume", "down", "outbound")
	waitDelivered(t, s, waiting[0])
	waitDelivered(t, s, waiting[1])

	// A new peer starts with an empty queue. A refused one costs nothing.
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-left\n"), 0600); err != nil {
		t.Fatal(err)
	}
	const deleted = "INFO deleted the queue left by an earlier peer"
	controlTestCommand(t, s.binary, s.site, false, "peer", "inbound", "set", "left", "feed-login", "--password-file", secret)
	if _, err := os.Stat(left); err != nil {
		t.Errorf("a refused command deleted the queue: %v", err)
	}
	s.control("peer", "inbound", "set", "left", "left-login", "--password-file", secret)
	if status := s.control("peer", "status", "left"); !strings.Contains(status, "outbound queue: 0 waiting") {
		t.Errorf("a new peer has the queue of an earlier one:\n%s", status)
	}
	if lines := waitLogLines(t, s.log, deleted); len(lines) != 1 || !strings.Contains(lines[0], left) {
		t.Errorf("want one line that names %s, got:\n%s", left, strings.Join(lines, "\n"))
	}

	// So does one whose directory went while gonn held the queue open.
	s.control("peer", "pause", "down", "outbound")
	s.feed("lost", 1, 0, 0, "goes with its peer\r\n")
	expectPeerFlowStatus(t, s.binary, s.site, "outbound queue: 1 waiting")
	if err := os.RemoveAll(peerDir); err != nil {
		t.Fatal(err)
	}
	s.control("reload")
	setDownstream(t, s.binary, s.site, "127.0.0.1:9")
	expectPeerFlowStatus(t, s.binary, s.site, "outbound queue: 0 waiting")
	waitLogged(t, s.log, deleted, 2)
	if found := dataBelow(t, s.site); len(found) != 0 {
		t.Errorf("data below the site directory: %v", found)
	}
}

func TestPeerRemoveUnknownPeer(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	if out := controlTestCommand(t, binary, site, false, "peer", "remove", "nobody"); !strings.Contains(out, `unknown peer "nobody"`) {
		t.Fatalf("unexpected refusal: %q", out)
	}
}
