package tests

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/management"
	"github.com/isotopp/gonn/internal/sitefile"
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
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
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
	if err := os.Mkdir(filepath.Dir(peerQueuePath(site, "bad")), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(peerQueuePath(site, "bad"), nil, 0600); err != nil {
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
		"down": {first, third}, "multi": {first, second},
	} {
		if ids := queuedIDs(t, peerQueuePath(site, name)); !reflect.DeepEqual(ids, expected) {
			t.Fatalf("%s queue contains %v, want %v", name, ids, expected)
		}
	}
	for _, name := range []string{"upstream", "path-peer"} {
		if _, err := os.Stat(peerQueuePath(site, name)); !os.IsNotExist(err) {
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
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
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
	path := peerQueuePath(site, "down")
	now := time.Now()
	send := func(id string) {
		t.Helper()
		conn, reader := dialIHAVEPeer(t, binary, site)
		defer conn.Close()
		offerArticle(t, conn, reader, id, ihaveArticle(id, "local.carried", now, "", "kept\r\n"), 235)
	}
	// Both are in the spool, so only the window tells them apart.
	send(expired)
	stop()
	entries := queueEntries(t, path)
	if len(entries) != 1 {
		t.Fatalf("queued: %+v; want one article", entries)
	}
	entries[0].QueuedAt = now.Add(-2 * time.Hour)
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	appendToQueue(t, path, entries...)

	stop = sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(func() { stop() })
	send(id)
	controlTestCommand(t, binary, site, true, "storage", "expire")
	stop()
	if ids := queuedIDs(t, path); len(ids) != 1 || ids[0] != id {
		t.Fatalf("the configured window did not remove expired work: %v", ids)
	}
}

// TestPathIdentityKeepsAnArticleFromItsPeer checks the loop check with a
// configured Path identity (RFC 5537 section 3.6): an article whose Path
// names the peer's identity, in another case, but not the peer's name is
// not queued for it, and peer status and peer list show the identity.
func TestPathIdentityKeepsAnArticleFromItsPeer(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for name, identity := range map[string]string{"aliased": "News.Aliased.Example", "other": ""} {
		args := []string{"peer", "outbound", "set", name, "127.0.0.1:1", name, "--password-file", secret}
		if identity != "" {
			args = append(args, "--path-identity", identity)
		}
		controlTestCommand(t, binary, site, true, args...)
		runSubscriptionCLI(t, binary, site, true, "limit", name, "*")
		runSubscriptionCLI(t, binary, site, true, "request", name, "*")
	}
	if status := controlTestCommand(t, binary, site, true, "peer", "status", "aliased"); !strings.Contains(status, "\npath identities: news.aliased.example\n") {
		t.Fatalf("peer status shows no path identity:\n%s", status)
	}
	var list management.PeerList
	if err := json.Unmarshal([]byte(controlTestCommand(t, binary, site, true, "peer", "list", "--output", "json")), &list); err != nil {
		t.Fatal(err)
	}
	identities := map[string][]string{}
	for _, peer := range list.Peers {
		identities[peer.Name] = peer.PathIdentities
	}
	if want := map[string][]string{"aliased": {"news.aliased.example"}, "other": {"other"}, "upstream": {"upstream"}}; !reflect.DeepEqual(identities, want) {
		t.Fatalf("peer list shows path identities %v; want %v", identities, want)
	}

	conn, reader := dialIHAVEPeer(t, binary, site)
	defer conn.Close()
	const id = "<named-by-identity@example.net>"
	raw := strings.Replace(ihaveArticle(id, "local.carried", time.Now(), "", "looped\r\n"),
		"Path: source.example", "Path: NEWS.aliased.example!source.example", 1)
	offerArticle(t, conn, reader, id, raw, 235)
	stop()

	if _, err := os.Stat(peerQueuePath(site, "aliased")); !os.IsNotExist(err) {
		t.Fatalf("an article naming the identity of peer aliased was queued for it: %v", err)
	}
	if ids := queuedIDs(t, peerQueuePath(site, "other")); len(ids) != 1 || ids[0] != id {
		t.Fatalf("peer other's queue = %v; want the article", ids)
	}
}
