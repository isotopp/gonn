package tests

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"gonn/internal/management"
	"gonn/internal/queue"
	"gonn/internal/sitefile"
)

func TestRetainedArrivalsQueueMatchingDownstreams(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	if err := os.WriteFile(filepath.Join(site, "storage.yaml"), []byte(
		"rules:\n  - name: discard\n    groups: local.trash\n    to: trash\n"+
			"  - name: fallback\n    groups: '*'\n    to: default\n"), 0600); err != nil {
		t.Fatal(err)
	}
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.carried")
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for name, patterns := range map[string]string{
		"bad": "*", "down": "far.*", "multi": "near.*,far.*", "path-peer": "*", "upstream": "*",
	} {
		controlTestCommand(t, binary, site, true, "peer", "outbound", "set", name, "127.0.0.1:1", name, "--password-file", secret)
		runSubscriptionCLI(t, binary, site, true, "limit", name, "*")
		runSubscriptionCLI(t, binary, site, true, "request", name, patterns)
	}

	// Fail the alphabetically first queue without affecting any other queue
	// or the inbound result once history and metadata were committed.
	if err := os.Mkdir(filepath.Join(site, "peers", "bad", "outbound.sqlite"), 0700); err != nil {
		t.Fatal(err)
	}
	conn, reader := dialIHAVEPeer(t, binary, site)
	defer conn.Close()
	now := time.Now()
	const first = "<old-selection@example.net>"
	const second = "<excluded-by-new-selection@example.net>"
	const third = "<new-selection@example.net>"
	const trash = "<trash-no-queue@example.net>"
	var names strings.Builder
	names.WriteString("local.carried,near.match")
	for i := range 64 {
		fmt.Fprintf(&names, ",padding.group%02d", i)
	}
	if names.Len() <= 512 {
		t.Fatalf("fixture prefix is only %d bytes", names.Len())
	}
	names.WriteString(",far.match")
	withPath := func(id, groups string) string {
		return strings.Replace(ihaveArticle(id, groups, now, "", ".retained\r\n"),
			"Path: source.example", "Path: PATH-PEER!source.example", 1)
	}
	offerArticle(t, conn, reader, first, withPath(first, names.String()), 235)
	runSubscriptionCLI(t, binary, site, true, "request", "down", "future.*")
	offerArticle(t, conn, reader, second, withPath(second, names.String()), 235)
	writeStreamingTestCommands(t, conn, streamingTestArticle(third, withPath(third, "local.carried,future.match")))
	expectStreamingResponse(t, reader, 239, third)
	offerArticle(t, conn, reader, trash, withPath(trash, "local.carried,future.match,local.trash"), 235)
	stop()

	for name, expected := range map[string][]string{
		"down": {third, first}, "multi": {second, first},
	} {
		path := filepath.Join(site, "peers", name, "outbound.sqlite")
		store, err := queue.Open(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		entries, err := store.Newest(t.Context(), now.Add(-7*24*time.Hour), 10)
		_ = store.Close()
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, entry := range entries {
			ids = append(ids, entry.MessageID)
		}
		if !reflect.DeepEqual(ids, expected) {
			t.Fatalf("%s queue contains %v, want %v", name, ids, expected)
		}
	}
	for _, name := range []string{"upstream", "path-peer"} {
		if _, err := os.Stat(filepath.Join(site, "peers", name, "outbound.sqlite")); !os.IsNotExist(err) {
			t.Fatalf("unexpected queue for excluded peer %s: %v", name, err)
		}
	}
}

func TestConfiguredOutboundQueueWindow(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, site)
	configureSubscriptionPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.carried")
	runSubscriptionCLI(t, binary, site, true, "limit", "down", "*")
	runSubscriptionCLI(t, binary, site, true, "request", "down", "*")

	peerDir := filepath.Join(site, "peers", "down")
	identityFile := filepath.Join(peerDir, "identity.yaml")
	peer, err := management.ReadPeer(identityFile)
	if err != nil {
		t.Fatal(err)
	}
	peer.Outbound.QueueWindow = time.Hour
	if err := sitefile.ReplaceYAML(identityFile, peer); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, true, "reload")
	configureSubscriptionPeer(t, binary, site) // Credential rotation preserves the window.

	const id = "<eligible@example.net>"
	const expired = "<expired@example.net>"
	path := filepath.Join(peerDir, "outbound.sqlite")
	// The daemon holds the queue open.
	store := openDaemonQueue(t, path)
	now := time.Now()
	if err := retryBusy(t, "enqueue "+expired, func() error {
		return store.Enqueue(t.Context(), expired, now.Add(-2*time.Hour), time.Time{})
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	conn, reader := dialIHAVEPeer(t, binary, site)
	defer conn.Close()
	offerArticle(t, conn, reader, id, ihaveArticle(id, "local.carried", now, "", "kept\r\n"), 235)
	stop()
	store, err = queue.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	entries, err := store.Newest(t.Context(), time.Time{}, 10)
	if err != nil || len(entries) != 1 || entries[0].MessageID != id {
		t.Fatalf("configured window did not remove expired work: %+v, %v", entries, err)
	}
}
