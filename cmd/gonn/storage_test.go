package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"gonn/internal/metadata"
	"gonn/internal/spool"
)

func TestStorageRulesActivateOnlyAfterSync(t *testing.T) {
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.carried")

	add := controlTestCommand(t, binary, site, true, "storage", "buffer", "add", "archive", "--size", "64KB")
	if !strings.Contains(add, "64 KiB") {
		t.Fatalf("capacity is not canonical: %q", add)
	}
	controlTestCommand(t, binary, site, true, "storage", "rule", "set", "archive-crossposts", "--groups", "local.target", "--to", "archive")
	controlTestCommand(t, binary, site, true, "storage", "rule", "set", "discard-other", "--groups", "local.other", "--to", "trash", "--before", "archive-crossposts")
	controlTestCommand(t, binary, site, true, "storage", "rule", "set", "archive-crossposts", "--groups", "local.target", "--to", "archive", "--before", "discard-other")
	controlTestCommand(t, binary, site, true, "reload")
	before := "<before-storage-sync@example.net>"
	sendStorageTestArticle(t, binary, site, before)
	archive := filepath.Join(site, "storage", "archive.cycbuff")
	if _, err := os.Stat(archive); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staging allocated archive before sync: %v", err)
	}
	stop()

	stop = startControlTestDaemon(t, binary, site)
	list := controlTestCommand(t, binary, site, true, "storage", "rule", "list")
	if !strings.Contains(list, "awaiting sync") {
		t.Fatalf("proposal is missing after restart: %q", list)
	}
	afterRestart := "<restarted-before-sync@example.net>"
	sendStorageTestArticle(t, binary, site, afterRestart)
	// Leave an incomplete file in the reserved path from an interrupted
	// allocation. The next sync should allocate the full buffer.
	incomplete := filepath.Join(filepath.Dir(archive), ".archive.cycbuff.pending")
	if err := os.WriteFile(incomplete, []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, true, "storage", "sync")
	info, err := os.Stat(archive)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != 64<<10 || info.Sys().(*syscall.Stat_t).Blocks*512 < 64<<10 {
		t.Fatalf("archive buffer did not preallocate 64 KiB: %v", info)
	}
	if _, err := os.Stat(incomplete); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("after publication, staging link stat error = %v; want absent", err)
	}
	afterSync := "<activated-archive@example.net>"
	sendStorageTestArticle(t, binary, site, afterSync)
	stop()
	stop = startControlTestDaemon(t, binary, site)
	afterActivatedRestart := "<restarted-after-sync@example.net>"
	sendStorageTestArticle(t, binary, site, afterActivatedRestart)
	stop()

	db, err := metadata.Open(t.Context(), filepath.Join(site, "storage", "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	assertBufferHasArticle(t, db, filepath.Join(site, "storage", "default.cycbuff"), before, afterRestart)
	assertBufferHasArticle(t, db, archive, afterSync, afterActivatedRestart)
}

func sendStorageTestArticle(t *testing.T, binary, site, id string) {
	t.Helper()
	conn, reader := dialIHAVEPeer(t, binary, site)
	defer conn.Close()
	offerArticle(t, conn, reader, id,
		ihaveArticle(id, "local.carried,local.target,local.other", time.Now(), "", "routing fixture\r\n"), 235)
}

func assertBufferHasArticle(t *testing.T, db *metadata.Store, path string, ids ...string) {
	t.Helper()
	buffer, err := spool.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer buffer.Close()
	for _, id := range ids {
		token, err := db.Token(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := buffer.Read(token)
		if err != nil || !strings.Contains(string(raw), "Message-ID: "+id+"\r\n") {
			t.Fatalf("%s lacks %s: %q, %v", path, id, raw, err)
		}
	}
}

func TestFailedStorageSyncPreservesActiveRulesAndRollsBackBuffers(t *testing.T) {
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.carried")

	dir := filepath.Join(site, "storage")
	occupied := filepath.Join(dir, "blocked.cycbuff")
	if err := os.WriteFile(occupied, []byte("unrelated local file"), 0600); err != nil {
		t.Fatal(err)
	}
	// First allocate one buffer, then encounter an occupied name on the
	// second. The first file should be rolled back, and the rule stays staged.
	controlTestCommand(t, binary, site, true, "storage", "buffer", "add", "new", "--size", "32K")
	controlTestCommand(t, binary, site, true, "storage", "buffer", "add", "blocked", "--size", "32KiB")
	controlTestCommand(t, binary, site, true, "storage", "rule", "set", "retained", "--groups", "local.*", "--to", "new")
	controlTestCommand(t, binary, site, false, "storage", "sync")
	if _, err := os.Stat(filepath.Join(dir, "new.cycbuff")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed sync left a new buffer: %v", err)
	}
	if raw, err := os.ReadFile(occupied); err != nil || string(raw) != "unrelated local file" {
		t.Fatalf("allocation failure changed occupied path: %q, %v", raw, err)
	}
	id := "<after-failed-sync@example.net>"
	sendStorageTestArticle(t, binary, site, id)

	controlTestCommand(t, binary, site, true, "storage", "rule", "remove", "default")
	if out := controlTestCommand(t, binary, site, false, "storage", "sync"); !strings.Contains(out, "final catch-all") {
		t.Fatalf("invalid proposed rules failed without a catch-all error: %q", out)
	}
	stop()

	db, err := metadata.Open(t.Context(), filepath.Join(site, "storage", "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	assertBufferHasArticle(t, db, filepath.Join(dir, "default.cycbuff"), id)
}

func TestBufferCapacityAliasesAreBinary(t *testing.T) {
	for _, unit := range []struct {
		want      int64
		canonical string
		aliases   []string
	}{
		{1 << 10, "1 KiB", []string{"1K", "1KB", "1KiB"}},
		{1 << 20, "1 MiB", []string{"1M", "1MB", "1MiB"}},
		{1 << 30, "1 GiB", []string{"1G", "1GB", "1GiB"}},
	} {
		for _, alias := range unit.aliases {
			size, err := parseBufferCapacity(alias)
			if err != nil || size != unit.want || formatBufferCapacity(size) != unit.canonical {
				t.Fatalf("%s = %d, %v; want %d (%s)", alias, size, err, unit.want, unit.canonical)
			}
		}
	}
}
