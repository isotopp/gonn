package tests

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A retired cycbuff that still holds articles cannot be removed. Marked for
// automatic removal, it stays until the expiry run that empties it, even
// across a restart, and the mark survives a sync of a pending proposal.
func TestAutomaticRemovalWaitsForTheExpiryThatEmptiesTheCycbuff(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	configureIHAVEPeer(t, binary, site)
	control := func(args ...string) string { return controlTestCommand(t, binary, site, true, args...) }
	refuse := func(args ...string) string { return controlTestCommand(t, binary, site, false, args...) }
	control("group", "add", "local.carried")
	control("config", "set", "articles.history-window", "2400h")

	const aged = "<auto-remove-aged@example.net>"
	conn, reader := dialIHAVEPeer(t, binary, site)
	old := time.Now().UTC().Add(-91 * 24 * time.Hour)
	offerArticle(t, conn, reader, aged, ihaveArticle(aged, "local.carried", old, "", "aged\r\n"), 235)
	conn.Close()

	control("storage", "buffer", "add", "replacement", "--size", "64KiB")
	control("storage", "rule", "set", "default", "--groups", "*", "--to", "replacement")
	control("storage", "sync")
	if out := refuse("storage", "buffer", "remove", "--automatic", "replacement"); !strings.Contains(out, "retire") {
		t.Fatalf("automatic removal of an active cycbuff: %q", out)
	}
	control("storage", "buffer", "retire", "default")
	if out := refuse("storage", "buffer", "remove", "default"); !strings.Contains(out, "1 article reference") {
		t.Fatalf("removal of a referenced cycbuff: %q", out)
	}

	// A pending proposal gets the mark too, so its sync keeps it.
	control("storage", "buffer", "add", "later", "--size", "64KiB")
	if out := control("storage", "buffer", "remove", "--automatic", "default"); !strings.Contains(out, "will be removed when empty (1 article reference remains)") {
		t.Fatalf("automatic removal output %q", out)
	}
	for _, name := range []string{"storage.yaml", "storage-proposed.yaml"} {
		if raw, err := os.ReadFile(filepath.Join(site, name)); err != nil || !strings.Contains(string(raw), "retired: true\n    auto-remove: true\n") {
			t.Fatalf("%s lacks the auto-remove mark:\n%s\n%v", name, raw, err)
		}
	}
	control("reload")
	control("storage", "sync")
	if out := control("storage", "buffer", "list"); !strings.Contains(out, "default\tdefault\t1 GiB\tretired, auto-remove\t1\n") {
		t.Fatalf("buffer list does not show the mark:\n%s", out)
	}
	stop()

	stop = startControlTestDaemon(t, binary, site)
	defer stop()
	path := filepath.Join(site, "storage", "default.cycbuff")
	control("storage", "expire")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expiry removed a cycbuff whose articles are within the history window: %v", err)
	}
	control("config", "set", "articles.history-window", "2160h")
	control("storage", "expire")
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("emptied cycbuff marked for automatic removal still exists: %v", err)
	}
	if out := control("storage", "buffer", "list"); strings.Contains(out, "\tdefault\t") {
		t.Fatalf("removed buffer still listed:\n%s", out)
	}
	if raw, err := os.ReadFile(filepath.Join(site, "storage.yaml")); err != nil || strings.Contains(string(raw), "auto-remove") {
		t.Fatalf("storage.yaml still lists the removed cycbuff:\n%s\n%v", raw, err)
	}
}

// A ready cycbuff goes at once. A marked one goes with the drain that
// clears its last reference.
func TestAutomaticRemovalOfReadyAndDrainedCycbuffs(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	defer startControlTestDaemon(t, binary, site)()
	configureIHAVEPeer(t, binary, site)
	control := func(args ...string) string { return controlTestCommand(t, binary, site, true, args...) }
	control("group", "add", "local.carried")
	sendStorageTestArticle(t, binary, site, "<auto-remove-drained@example.net>")

	control("storage", "buffer", "add", "replacement", "--size", "64KiB")
	control("storage", "buffer", "add", "empty", "--size", "64KiB")
	control("storage", "rule", "set", "default", "--groups", "*", "--to", "replacement")
	control("storage", "sync")
	control("storage", "buffer", "retire", "empty")
	if out := control("storage", "buffer", "remove", "--automatic", "empty"); out != "removed buffer empty\n" {
		t.Fatalf("automatic removal of a ready cycbuff: %q", out)
	}
	if _, err := os.Stat(filepath.Join(site, "storage", "empty.cycbuff")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ready cycbuff still exists: %v", err)
	}

	control("storage", "buffer", "retire", "default")
	control("storage", "buffer", "remove", "--automatic", "default")
	if out := control("storage", "buffer", "drain", "default"); out != "expired 1 article(s) in buffer default\nremoved buffer default\n" {
		t.Fatalf("drain output %q", out)
	}
	if _, err := os.Stat(filepath.Join(site, "storage", "default.cycbuff")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("drained cycbuff marked for automatic removal still exists: %v", err)
	}
	// Somebody drained it, and gonn removed it. It is written a moment after.
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		out := control("admin", "log", "--kind", "own")
		if strings.Contains(out, "\tgonn\tstorage.buffer.remove\tdefault\t-\tdone\n") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the removal is not in the journal:\n%s", out)
		}
	}
}

// Cleanup removes exactly the retired cycbuffs that are ready for removal
// and says why it keeps the other retired ones.
func TestCleanupRemovesReadyCycbuffsAndReportsTheRest(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	defer startControlTestDaemon(t, binary, site)()
	configureIHAVEPeer(t, binary, site)
	control := func(args ...string) string { return controlTestCommand(t, binary, site, true, args...) }
	control("group", "add", "local.carried")
	if out := control("storage", "buffer", "cleanup"); out != "no retired buffers\n" {
		t.Fatalf("cleanup without retired cycbuffs: %q", out)
	}
	sendStorageTestArticle(t, binary, site, "<cleanup-kept-1@example.net>")
	sendStorageTestArticle(t, binary, site, "<cleanup-kept-2@example.net>")

	for _, name := range []string{"spare1", "replacement", "spare2"} {
		control("storage", "buffer", "add", name, "--size", "64KiB")
	}
	control("storage", "rule", "set", "default", "--groups", "*", "--to", "replacement")
	control("storage", "sync")
	for _, name := range []string{"default", "spare1", "spare2"} {
		control("storage", "buffer", "retire", name)
	}
	const report = "kept buffer default: 2 article references remain\n" +
		"removed buffer spare1\n" +
		"removed buffer spare2\n"
	if out := control("storage", "buffer", "cleanup"); out != report {
		t.Fatalf("cleanup output:\n%s\nwant:\n%s", out, report)
	}
	for name, kept := range map[string]bool{"default": true, "replacement": true, "spare1": false, "spare2": false} {
		_, err := os.Stat(filepath.Join(site, "storage", name+".cycbuff"))
		if kept && err != nil || !kept && !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("cycbuff %s after cleanup: kept=%v, stat error %v", name, kept, err)
		}
	}
	const list = "Metabuf\tMember\tCapacity\tWrite state\tRetained articles\n" +
		"default\tdefault\t1 GiB\tretired\t2\n" +
		"spare1\t-\t-\t-\t-\n" +
		"replacement\treplacement\t64 KiB\tactive\t0\n" +
		"spare2\t-\t-\t-\t-\n"
	if out := control("storage", "buffer", "list"); out != list {
		t.Fatalf("buffer list after cleanup:\n%s\nwant:\n%s", out, list)
	}
}
