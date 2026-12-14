package tests

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// gonn peer remove refuses while the peer has waiting outbound work, and
// otherwise ends its sessions, unregisters it and moves its directory to
// peers/.removed/ (decision 3 of the operator interface).
func TestPeerRemoveRefusesWaitingWorkThenMovesThePeerAside(t *testing.T) {
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, site)
	configureBidirectionalInbound(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
	// Port 9 on loopback takes no connection; the pause keeps the work
	// waiting rather than in transfer.
	setDownstream(t, binary, site, "127.0.0.1:9")
	subscribeDownstream(t, binary, site)
	controlTestCommand(t, binary, site, true, "peer", "pause", "down", "outbound")

	up, upReader := dialIHAVEPeer(t, binary, site)
	defer up.Close()
	const id = "<waiting-for-removal@example.net>"
	offerArticle(t, up, upReader, id, ihaveArticle(id, "local.carried", time.Now(), "", "fixture\r\n"), 235)
	expectPeerFlowStatus(t, binary, site, "outbound queue: 1 waiting")

	out := controlTestCommand(t, binary, site, false, "peer", "remove", "down")
	if !strings.Contains(out, "1 waiting") || !strings.Contains(out, "gonn peer purge down") {
		t.Fatalf("refusal does not name the waiting work and peer purge: %q", out)
	}
	peerDir := filepath.Join(site, "peers", "down")
	if _, err := os.Stat(filepath.Join(peerDir, "identity.yaml")); err != nil {
		t.Fatalf("refused removal changed the peer directory: %v", err)
	}
	expectPeerFlowStatus(t, binary, site, "outbound queue: 1 waiting")

	session, sessionReader := dialPeerFlowInbound(t, binary, site, 281)
	defer session.Close()
	controlTestCommand(t, binary, site, true, "peer", "purge", "down")
	controlTestCommand(t, binary, site, true, "peer", "remove", "down")

	if line, err := sessionReader.ReadString('\n'); !errors.Is(err, io.EOF) {
		t.Fatalf("the removed peer's session stayed open: %q, %v", line, err)
	}
	rejected, _ := dialPeerFlowInbound(t, binary, site, 481)
	rejected.Close()
	if list := controlTestCommand(t, binary, site, true, "peer", "list"); strings.Contains(list, "down") {
		t.Fatalf("peer list still shows the removed peer: %q", list)
	}
	controlTestCommand(t, binary, site, false, "peer", "status", "down")

	if _, err := os.Lstat(peerDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("peers/down is still there: %v", err)
	}
	moved, err := filepath.Glob(filepath.Join(site, "peers", ".removed", "down-*"))
	if err != nil || len(moved) != 1 {
		t.Fatalf("want one peers/.removed/down-* directory, got %v (%v)", moved, err)
	}
	stamp := strings.TrimPrefix(filepath.Base(moved[0]), "down-")
	if _, err := time.Parse("20060102T150405Z", stamp); err != nil {
		t.Fatalf("moved directory %q does not end in a UTC time: %v", moved[0], err)
	}
	for _, file := range []string{"identity.yaml", "outbound.sqlite"} {
		if _, err := os.Stat(filepath.Join(moved[0], file)); err != nil {
			t.Fatalf("moved directory lacks %s: %v", file, err)
		}
	}
	// The other peer is untouched.
	if _, err := os.Stat(filepath.Join(site, "peers", "upstream", "identity.yaml")); err != nil {
		t.Fatal(err)
	}

	// The name can be used again, with a fresh queue, also after a reload.
	configureBidirectionalInbound(t, binary, site)
	setDownstream(t, binary, site, "127.0.0.1:9")
	controlTestCommand(t, binary, site, true, "reload")
	expectPeerFlowStatus(t, binary, site, "inbound: active", "outbound: active", "outbound queue: 0 waiting")
	again, _ := dialPeerFlowInbound(t, binary, site, 281)
	again.Close()
}

func TestPeerRemoveUnknownPeer(t *testing.T) {
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	if out := controlTestCommand(t, binary, site, false, "peer", "remove", "nobody"); !strings.Contains(out, `unknown peer "nobody"`) {
		t.Fatalf("unexpected refusal: %q", out)
	}
}
