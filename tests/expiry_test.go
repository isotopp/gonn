package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articles/articlestest"
	"github.com/isotopp/gonn/internal/peerqueue"
	"github.com/isotopp/gonn/internal/spool"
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
	defer func() { stop() }()
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
	for _, name := range []string{"short", "long"} {
		secret := filepath.Join(t.TempDir(), "password")
		if err := os.WriteFile(secret, []byte("queue-fixture-secret\n"), 0600); err != nil {
			t.Fatal(err)
		}
		controlTestCommand(t, binary, site, true, "peer", "outbound", "set", name, "127.0.0.1:1", "gonn", "--password-file", secret)
		runSubscriptionCLI(t, binary, site, true, "limit", name, "*")
		runSubscriptionCLI(t, binary, site, true, "request", name, "*")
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
	for _, name := range []string{"short", "long"} { // So only the expiry run looks at the queues.
		controlTestCommand(t, binary, site, true, "peer", "pause", name, "outbound")
	}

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

	// Each queue is left with one article two hours old and one from now, and so
	// with two segments.
	stop()
	_ = conn.Close()
	for _, name := range []string{"short", "long"} {
		path := peerQueuePath(site, name)
		queued := map[string]peerqueue.Entry{}
		for _, entry := range queueEntries(t, path) {
			queued[entry.MessageID] = entry
		}
		if err := os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
		older, newer := queued[kept], queued[wrappedRecent]
		older.QueuedAt, newer.QueuedAt = now.Add(-2*time.Hour), now
		appendToQueue(t, path, older, newer)
	}
	stop = startControlTestDaemon(t, binary, site)
	conn, reader = dialIHAVEPeer(t, binary, site)
	defer conn.Close()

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
	if ids := queuedIDs(t, peerQueuePath(site, "short")); len(ids) != 0 {
		t.Fatalf("short queue = %v", ids)
	}
	if ids := queuedIDs(t, peerQueuePath(site, "long")); len(ids) != 1 || ids[0] != kept {
		t.Fatalf("long queue = %v; want only %s", ids, kept)
	}

	sendNNTPCommand(t, conn, reader, "IHAVE "+wrappedRecent, 435)
	// An article that history has forgotten is refused for its date.
	offerArticle(t, conn, reader, forgotten, ihaveArticle(forgotten, "local.carried", longAgo, "", "older than cutoff\r\n"), 437)
	// The 3.6 KiB wrap fixture was overwritten by the later retired
	// article, so expiry cleared every physical reference from default.
	controlTestCommand(t, binary, site, true, "storage", "buffer", "remove", "default")
}
