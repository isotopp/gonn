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

// gonn peer remove takes the peer out of the registry, ends its sessions,
// discards its waiting work and moves its directory to peers/.removed/
// (decision 3 of the operator interface, as revised on 2026-12-14).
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
	queueFiles, _ := filepath.Glob(filepath.Join(moved[0], "outbound.sqlite*"))
	if len(queueFiles) != 0 {
		t.Fatalf("the discarded queue is still in the backup: %v", queueFiles)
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
