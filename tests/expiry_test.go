package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gonn/internal/articles"
	"gonn/internal/articles/articlestest"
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
	// History goes by the week in which an article arrived, and the daemon
	// files with today's date. So this entry is put there before it starts.
	const forgotten = "<forgotten@example.net>"
	longAgo := time.Now().AddDate(0, 0, -200)
	db := openArticles(t, site)
	if err := db.Remember(t.Context(), articles.History{MessageID: forgotten, PostedAt: longAgo, ArrivedAt: longAgo}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	stop := startControlTestDaemon(t, binary, site)
	defer stop()
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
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
	if err := os.WriteFile(shortIdentity, append(doc, []byte("  queue-window: 1h\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, true, "reload")

	controlTestCommand(t, binary, site, true, "config", "set", "articles.history-window", "2400h")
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
	controlTestCommand(t, binary, site, true, "config", "set", "articles.history-window", "2160h")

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

	if out := controlTestCommand(t, binary, site, true, "config", "show"); !strings.Contains(out, "expire-at: \"03:14\"") {
		t.Fatalf("default expiry schedule missing: %q", out)
	}
	controlTestCommand(t, binary, site, false, "config", "set", "articles.expire-at", "25:99")
	controlTestCommand(t, binary, site, true, "config", "set", "articles.expire-at", "04:05")
	sendNNTPCommand(t, conn, reader, "IHAVE "+forgotten, 435)
	if out := controlTestCommand(t, binary, site, true, "storage", "expire"); !strings.Contains(out, ", 1 weeks of history,") {
		t.Fatalf("storage expire = %q; want one week of history forgotten", out)
	}
	db = openArticles(t, site)
	if known, _ := articlestest.Lookup(t, db.Store, forgotten); known {
		t.Fatalf("%s is still in history after its week expired", forgotten)
	}
	// The others arrived this week, so their history stays, whatever their
	// dates are.
	for _, id := range []string{wrappedOld, retired, wrappedRecent} {
		if known, article := articlestest.Lookup(t, db.Store, id); !known || article != nil {
			t.Fatalf("%s: known %v, article %+v; want history without a body", id, known, article)
		}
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
	// An article that history has forgotten is refused for its date.
	offerArticle(t, conn, reader, forgotten, ihaveArticle(forgotten, "local.carried", longAgo, "", "older than cutoff\r\n"), 437)
	// The 3.6 KiB wrap fixture was overwritten by the later retired
	// article, so expiry cleared every physical reference from default.
	controlTestCommand(t, binary, site, true, "storage", "buffer", "remove", "default")
}
