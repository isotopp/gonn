package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gonn/internal/metadata"
	"gonn/internal/queue"
	"gonn/internal/spool"

	"gonn/internal/site"
)

func TestOperatorExpireSweepsBodiesHistoryAndQueues(t *testing.T) {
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
		store, err := queue.Open(t.Context(), filepath.Join(site, "peers", name, "outbound.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		q[name] = store
		for id, at := range map[string]time.Time{wrappedRecent: now, kept: now.Add(-2 * time.Hour)} {
			if err := store.Enqueue(t.Context(), id, at, time.Time{}); err != nil {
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

func TestExpiryKeepsAbsentHistoryAtExactCutoff(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	path := filepath.Join(dir, "test.cycbuff")
	if err := spool.Create(path, 16<<10); err != nil {
		t.Fatal(err)
	}
	rawBuffer, err := spool.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer rawBuffer.Close()
	db, err := metadata.Open(ctx, filepath.Join(dir, "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, time.November, 29, 11, 14, 0, 123, time.UTC)
	settings := site.DefaultArticleSettings()
	cutoff := now.Add(-settings.HistoryWindow)
	for id, posted := range map[string]time.Time{
		"<exact@example.net>": cutoff,
		"<older@example.net>": cutoff.Add(-time.Nanosecond),
	} {
		token, err := rawBuffer.Store([]byte(id))
		if err != nil {
			t.Fatal(err)
		}
		entry := metadata.Article{
			History: metadata.History{MessageID: id, PostedAt: posted, ArrivedAt: now},
			Body:    &metadata.BodyMetadata{Token: token, Newsgroups: []string{"local.test"}, FiledGroups: []string{"local.test"}},
		}
		if err := db.File(ctx, entry, ""); err != nil {
			t.Fatal(err)
		}
	}
	buffer := &storageBuffer{Buffer: rawBuffer, retired: true}
	s := &controlServer{
		cfg:       site.Config{Articles: settings},
		admission: &articleAdmission{history: db},
		storage: &storageManager{active: activeStorage{
			config:  storageConfiguration{Buffers: []storageBufferSettings{{Name: "test", Retired: true}}},
			buffers: map[string]*storageBuffer{"test": buffer},
		}},
	}
	if result, err := s.expire(ctx, now); err != nil || result.Bodies != 2 || result.History != 1 {
		t.Fatalf("expiry at cutoff: %+v, %v", result, err)
	}
	atCutoff, err := db.Lookup(ctx, "<exact@example.net>")
	if err != nil || atCutoff.Body != nil {
		t.Fatalf("article at cutoff must retain history without its body: %+v, %v", atCutoff, err)
	}
	if _, err := db.Lookup(ctx, "<older@example.net>"); !errors.Is(err, metadata.ErrUnknown) {
		t.Fatalf("history older than cutoff returned %v", err)
	}
}

func TestScheduledExpiryUsesLocalTimeAndReschedules(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	local := time.FixedZone("server local", -5*60*60)
	first := time.Date(2026, time.November, 29, 3, 13, 30, 0, local)

	type timer struct {
		delay time.Duration
		fire  chan time.Time
	}
	armed := make(chan timer, 4)
	ran := make(chan time.Time, 1)
	changed := make(chan struct{}, 1)
	done := make(chan error, 1)
	var now atomic.Pointer[time.Time]
	now.Store(&first)
	var schedule atomic.Value
	schedule.Store(site.DefaultExpiryTime)
	clock := expiryClock{
		now: func() time.Time { return *now.Load() },
		timer: func(delay time.Duration) (<-chan time.Time, func()) {
			next := timer{delay: delay, fire: make(chan time.Time, 1)}
			armed <- next
			return next.fire, func() {}
		},
	}
	go func() {
		done <- runDailyExpiry(ctx, changed, clock,
			func() string { return schedule.Load().(string) },
			func(at time.Time) { ran <- at })
	}()

	readTimer := func() timer {
		t.Helper()
		select {
		case next := <-armed:
			return next
		case <-ctx.Done():
			t.Fatal("scheduler did not arm another timer")
			return timer{}
		}
	}
	initial := readTimer()
	if initial.delay != 30*time.Second {
		t.Fatalf("initial delay = %s; want 30s to local 03:14", initial.delay)
	}
	fired := first.Add(initial.delay)
	now.Store(&fired)
	initial.fire <- fired
	select {
	case at := <-ran:
		if !at.Equal(fired) {
			t.Fatalf("expiry executed at %s; want %s", at, fired)
		}
	case <-ctx.Done():
		t.Fatal("scheduled expiry did not run")
	}
	if next := readTimer(); next.delay != 24*time.Hour {
		t.Fatalf("daily delay = %s; want 24h", next.delay)
	}
	schedule.Store("04:05")
	changed <- struct{}{}
	if next := readTimer(); next.delay != 51*time.Minute {
		t.Fatalf("delay after configuration change = %s; want 51m", next.delay)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
