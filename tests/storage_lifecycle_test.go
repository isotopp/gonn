package tests

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/spool"
)

func TestRetireDrainAndRemoveCycbuffs(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
	const original = "<retained-before-replacement@example.net>"
	conn, reader := dialIHAVEPeer(t, binary, site)
	posted := time.Now().UTC().Truncate(time.Second)
	offerArticle(t, conn, reader, original, ihaveArticle(original, "local.carried", posted, "", "original article\r\n"), 235)
	conn.Close()

	controlTestCommand(t, binary, site, false, "storage", "buffer", "retire", "default")
	controlTestCommand(t, binary, site, true, "storage", "buffer", "add", "replacement", "--size", "64KiB")
	controlTestCommand(t, binary, site, true, "storage", "buffer", "add", "empty", "--size", "64KiB")
	controlTestCommand(t, binary, site, true, "storage", "rule", "set", "default", "--groups", "*", "--to", "replacement")
	controlTestCommand(t, binary, site, true, "storage", "sync")
	controlTestCommand(t, binary, site, true, "storage", "buffer", "retire", "default")
	const replacement = "<retained-after-replacement@example.net>"
	sendStorageTestArticle(t, binary, site, replacement)

	list := controlTestCommand(t, binary, site, true, "storage", "buffer", "list")
	for _, fields := range []string{"default\tdefault\t1 GiB\tretired\t1", "replacement\treplacement\t64 KiB\tactive\t1"} {
		if !strings.Contains(list, fields) {
			t.Fatalf("buffer list missing %q: %q", fields, list)
		}
	}
	details := controlTestCommand(t, binary, site, true, "storage", "buffer", "list", "default")
	deadline := posted.Add(90 * 24 * time.Hour)
	if !strings.Contains(details, original+"\t"+posted.Format(time.RFC3339)+"\t"+deadline.Format(time.RFC3339)) {
		t.Fatalf("buffer detail missing posting times: %q", details)
	}
	stop()

	dir := filepath.Join(site, "storage")
	db := openArticles(t, site)
	assertBufferHasArticle(t, db, filepath.Join(dir, "default.cycbuff"), original)
	assertBufferHasArticle(t, db, filepath.Join(dir, "replacement.cycbuff"), replacement)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	stop = startControlTestDaemon(t, binary, site)
	controlTestCommand(t, binary, site, false, "storage", "buffer", "remove", "default")
	if out := controlTestCommand(t, binary, site, true, "storage", "buffer", "drain", "default"); !strings.Contains(out, "1 article") {
		t.Fatalf("drain did not report affected article: %q", out)
	}
	db = openArticles(t, site)
	if _, err := db.Token(t.Context(), original); !errors.Is(err, spool.ErrUnavailable) {
		t.Fatalf("drained article token: %v", err)
	}
	if known, err := db.Known(t.Context(), original); !known || err != nil {
		t.Fatalf("drained article history: known=%v, error=%v", known, err)
	}
	controlTestCommand(t, binary, site, true, "storage", "buffer", "remove", "default")
	if _, err := os.Stat(filepath.Join(dir, "default.cycbuff")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("drained retired buffer still exists: %v", err)
	}
	controlTestCommand(t, binary, site, false, "storage", "buffer", "remove", "empty")
	controlTestCommand(t, binary, site, true, "storage", "buffer", "retire", "empty")
	controlTestCommand(t, binary, site, true, "storage", "buffer", "remove", "empty")
	if _, err := os.Stat(filepath.Join(dir, "empty.cycbuff")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty retired buffer still exists: %v", err)
	}
	stop()

	stop = startControlTestDaemon(t, binary, site)
	defer stop()
	if _, err := openArticles(t, site).Token(t.Context(), original); !errors.Is(err, spool.ErrUnavailable) {
		t.Fatalf("drained article returned after restart: %v", err)
	}
}

func TestDrainedCycbuffIsReadyForRemovalAndKeepsHistoryWindow(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	defer stop()
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
	controlTestCommand(t, binary, site, true, "config", "set", "articles.history-window", "2400h")

	const recent = "<drained-recent@example.net>"
	const aged = "<drained-aged@example.net>"
	now := time.Now().UTC()
	old := now.Add(-91 * 24 * time.Hour)
	conn, reader := dialIHAVEPeer(t, binary, site)
	defer conn.Close()
	offerArticle(t, conn, reader, recent, ihaveArticle(recent, "local.carried", now, "", "recent\r\n"), 235)
	offerArticle(t, conn, reader, aged, ihaveArticle(aged, "local.carried", old, "", "aged\r\n"), 235)

	controlTestCommand(t, binary, site, true, "storage", "buffer", "add", "replacement", "--size", "64KiB")
	controlTestCommand(t, binary, site, true, "storage", "rule", "set", "default", "--groups", "*", "--to", "replacement")
	controlTestCommand(t, binary, site, true, "storage", "sync")
	controlTestCommand(t, binary, site, true, "storage", "buffer", "retire", "default")
	if out := controlTestCommand(t, binary, site, true, "storage", "buffer", "drain", "default"); !strings.Contains(out, "expired 2 article(s)") {
		t.Fatalf("drain did not report both articles: %q", out)
	}
	controlTestCommand(t, binary, site, true, "storage", "buffer", "remove", "default")
	if _, err := os.Stat(filepath.Join(site, "storage", "default.cycbuff")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("drained retired buffer still exists: %v", err)
	}

	// Drained articles stay known as duplicates for the history window after
	// their arrival, also the one whose own date is older than the window.
	sendNNTPCommand(t, conn, reader, "IHAVE "+recent, 435)
	sendNNTPCommand(t, conn, reader, "IHAVE "+aged, 435)
	controlTestCommand(t, binary, site, true, "config", "set", "articles.history-window", "2160h")
	controlTestCommand(t, binary, site, true, "storage", "expire")
	sendNNTPCommand(t, conn, reader, "IHAVE "+recent, 435)
	sendNNTPCommand(t, conn, reader, "IHAVE "+aged, 435)
}
