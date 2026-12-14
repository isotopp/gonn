package tests

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gonn/internal/metadata"
	"gonn/internal/queue"
	"gonn/internal/spool"
)

func TestOperatorExpireSweepsBodiesHistoryAndQueues(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	dir := filepath.Join(site, "storage")
	defaultPath := filepath.Join(dir, "default.cycbuff")
	if err := os.Remove(defaultPath); err != nil {
		t.Fatal(err)
	}
	if err := spool.Create(defaultPath, 16<<10); err != nil {
		t.Fatal(err)
	}
	stop := startControlTestDaemon(t, binary, site)
	defer stop()
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.carried")
	for _, name := range []string{"short", "long"} {
		secret := filepath.Join(t.TempDir(), "password")
		if err := os.WriteFile(secret, []byte("queue-fixture-secret\n"), 0600); err != nil {
			t.Fatal(err)
		}
		controlTestCommand(t, binary, site, true, "peer", "outbound", "set", name, "127.0.0.1:1", "gonn", "--password-file", secret)
	}
	shortIdentity := filepath.Join(site, "peers", "short", "identity.yaml")
	doc, err := os.ReadFile(shortIdentity)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shortIdentity, append(doc, []byte("    queue-window: 1h\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, true, "reload")

	controlTestCommand(t, binary, site, true, "operator", "config", "set", "articles.history-window", "2400h")
	const wrappedOld = "<wrapped-old@example.net>"
	const wrappedRecent = "<wrapped-recent@example.net>"
	const retired = "<expired-retired@example.net>"
	const kept = "<still-available@example.net>"
	now := time.Now().UTC()
	old := now.Add(-91 * 24 * time.Hour)
	conn, reader := dialIHAVEPeer(t, binary, site)
	defer conn.Close()
	send := func(id string, posted time.Time, body string) {
		t.Helper()
		offerArticle(t, conn, reader, id, ihaveArticle(id, "local.carried", posted, "", body+"\r\n"), 235)
	}
	send(wrappedOld, old, "old wrapped")
	send(wrappedRecent, now, "recent wrapped")
	send("<force-wrap@example.net>", now, strings.Repeat("x", 3600))
	send(retired, old, "retired buffer article")

	controlTestCommand(t, binary, site, true, "storage", "buffer", "add", "replacement", "--size", "64KiB")
	controlTestCommand(t, binary, site, true, "storage", "rule", "set", "default", "--groups", "*", "--to", "replacement")
	controlTestCommand(t, binary, site, true, "storage", "sync")
	controlTestCommand(t, binary, site, true, "storage", "buffer", "retire", "default")
	send(kept, old, "active buffer keeps an old article")
	controlTestCommand(t, binary, site, true, "operator", "config", "set", "articles.history-window", "2160h")

	q := make(map[string]*queue.Store)
	for _, name := range []string{"short", "long"} {
		store := openDaemonQueue(t, filepath.Join(site, "peers", name, "outbound.sqlite"))
		defer store.Close()
		q[name] = store
		for id, at := range map[string]time.Time{wrappedRecent: now, kept: now.Add(-2 * time.Hour)} {
			if err := retryBusy(t, "enqueue "+id, func() error { return store.Enqueue(t.Context(), id, at, time.Time{}) }); err != nil {
				t.Fatal(err)
			}
		}
	}

	if out := controlTestCommand(t, binary, site, true, "operator", "config", "show"); !strings.Contains(out, "expire-at: \"03:14\"") {
		t.Fatalf("default expiry schedule missing: %q", out)
	}
	controlTestCommand(t, binary, site, false, "operator", "config", "set", "articles.expire-at", "25:99")
	controlTestCommand(t, binary, site, true, "operator", "config", "set", "articles.expire-at", "04:05")
	controlTestCommand(t, binary, site, true, "operator", "expire")
	db, err := metadata.Open(t.Context(), filepath.Join(dir, "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, id := range []string{wrappedOld, retired} {
		if _, err := db.Lookup(t.Context(), id); !errors.Is(err, metadata.ErrUnknown) {
			t.Fatalf("expired old article %s still has history: %v", id, err)
		}
	}
	recent, err := db.Lookup(t.Context(), wrappedRecent)
	if err != nil || recent.Body != nil {
		t.Fatalf("recent wrapped article = %+v, %v; want history without a body reference", recent, err)
	}
	if _, err := db.Token(t.Context(), kept); err != nil {
		t.Fatalf("expiry discarded an old body in an active cycbuff: %v", err)
	}
	if list, err := q["short"].Newest(t.Context(), time.Time{}, 10); err != nil || len(list) != 0 {
		t.Fatalf("short queue = %v, %v", list, err)
	}
	if list, err := q["long"].Newest(t.Context(), time.Time{}, 10); err != nil || len(list) != 1 || list[0].MessageID != kept {
		t.Fatalf("long queue = %v, %v; want only %s", list, err, kept)
	}

	sendNNTPCommand(t, conn, reader, "IHAVE "+wrappedRecent, 435)
	offerArticle(t, conn, reader, wrappedOld, ihaveArticle(wrappedOld, "local.carried", old, "", "older than cutoff\r\n"), 437)
	// The 3.6 KiB wrap fixture was overwritten by the later retired
	// article, so expiry cleared every physical reference from default.
	controlTestCommand(t, binary, site, true, "storage", "buffer", "remove", "default")
}
