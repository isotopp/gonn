package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"gonn/internal/metadata"
)

// A site configured before metabufs existed names cycbuffs in its rules and
// has no metabufs section. It keeps working, and its next saved storage
// configuration spells out the implicit same-named metabufs.
func TestPreMetabufSiteKeepsWorkingAndWritesMigratedSection(t *testing.T) {
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	active := filepath.Join(site, "storage.yaml")
	const preMetabuf = "buffers:\n  - name: default\n    size: 1 GiB\n" +
		"rules:\n  - name: default\n    groups: '*'\n    to: default\n"
	if err := os.WriteFile(active, []byte(preMetabuf), 0600); err != nil {
		t.Fatal(err)
	}
	stop := startControlTestDaemon(t, binary, site)
	configureIHAVEPeer(t, binary, site)
	control := func(args ...string) string { return controlTestCommand(t, binary, site, true, args...) }
	control("operator", "group", "add", "local.carried")
	const stored = "<stored-before-metabufs@example.net>"
	sendStorageTestArticle(t, binary, site, stored)
	stop()

	stop = sync.OnceFunc(startControlTestDaemon(t, binary, site))
	defer stop()
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-reader\n"), 0600); err != nil {
		t.Fatal(err)
	}
	control("user", "add", "reader-fixture", "--groups", "local.*", "--password-file", secret)
	control("operator", "config", "set", "reader.implicit-tls", "127.0.0.1:0")
	control("operator", "config", "set", "reader.enabled", "true")
	conn, read := connectReaderFixture(t, site, transitTestAddress(t, control("stats"), "reader implicit TLS"), false)
	defer conn.Close()
	readerFixtureAuth(t, conn, read, "reader-fixture", "fixture-reader", 281)
	browseResponse(t, conn, read, "STAT "+stored, "223 0 "+stored)

	const filed = "<filed-before-migration@example.net>"
	sendStorageTestArticle(t, binary, site, filed)
	browseResponse(t, conn, read, "STAT "+filed, "223 0 "+filed)
	control("reload")
	if raw, err := os.ReadFile(active); err != nil || string(raw) != preMetabuf {
		t.Fatalf("reload rewrote storage.yaml: %q, %v", raw, err)
	}

	const migrated = "metabufs:\n    - name: default\n      members:\n        - default\n"
	control("storage", "rule", "set", "local", "--groups", "local.*", "--to", "default")
	if raw, err := os.ReadFile(filepath.Join(site, "storage-proposed.yaml")); err != nil || !strings.Contains(string(raw), migrated) {
		t.Fatalf("proposal lacks the migrated metabufs section: %q, %v", raw, err)
	}
	control("storage", "sync")
	if raw, err := os.ReadFile(active); err != nil || !strings.Contains(string(raw), migrated) {
		t.Fatalf("storage.yaml lacks the migrated metabufs section: %q, %v", raw, err)
	}
	const afterSync = "<filed-after-migration@example.net>"
	sendStorageTestArticle(t, binary, site, afterSync)
	browseResponse(t, conn, read, "STAT "+afterSync, "223 0 "+afterSync)
	control("reload")
	stop()

	db, err := metadata.Open(t.Context(), filepath.Join(site, "storage", "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	assertBufferHasArticle(t, db, filepath.Join(site, "storage", "default.cycbuff"), stored, filed, afterSync)
}

// A rule names a metabuf, and an article it selects lands in the metabuf's
// first active member. The metabuf "news" shares its name with its first
// member, so the rule names the metabuf, not the cycbuff.
func TestArticleFiledThroughMetabufLandsInFirstActiveMember(t *testing.T) {
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	configureIHAVEPeer(t, binary, site)
	control := func(args ...string) string { return controlTestCommand(t, binary, site, true, args...) }
	control("operator", "group", "add", "local.carried")
	writeStorageProposal(t, site, "buffers:\n"+
		"  - {name: default, size: 1 GiB}\n  - {name: news, size: 64 KiB}\n  - {name: extra, size: 64 KiB}\n"+
		"metabufs:\n  - {name: default, members: [default]}\n  - {name: news, members: [news, extra]}\n"+
		"rules:\n  - {name: default, groups: '*', to: news}\n")
	control("storage", "sync")
	const first = "<filed-in-first-member@example.net>"
	sendStorageTestArticle(t, binary, site, first)

	control("storage", "buffer", "retire", "news")
	const second = "<filed-after-first-member-retired@example.net>"
	sendStorageTestArticle(t, binary, site, second)
	if out := controlTestCommand(t, binary, site, false, "storage", "buffer", "retire", "extra"); !strings.Contains(out, `"news"`) {
		t.Fatalf("retiring the last active member of a named metabuf was not refused for it: %q", out)
	}
	control("storage", "buffer", "retire", "default")
	stop()

	dir := filepath.Join(site, "storage")
	db, err := metadata.Open(t.Context(), filepath.Join(dir, "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	assertBufferHasArticle(t, db, filepath.Join(dir, "news.cycbuff"), first)
	assertBufferHasArticle(t, db, filepath.Join(dir, "extra.cycbuff"), second)
}

func writeStorageProposal(t *testing.T, site, proposal string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(site, "storage-proposed.yaml"), []byte(proposal), 0600); err != nil {
		t.Fatal(err)
	}
}

// Sync and reload refuse storage configurations whose rules or metabufs do
// not resolve, and keep the active configuration.
func TestStorageSyncAndReloadRejectInvalidMetabufConfigurations(t *testing.T) {
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	defer startControlTestDaemon(t, binary, site)()
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.carried")
	const buffers = "buffers:\n  - {name: default, size: 1 GiB}\n"
	const catchAll = "  - {name: default, groups: '*', to: default}\n"
	for _, invalid := range []struct{ name, config, want string }{
		{"unknown metabuf",
			buffers + "rules:\n  - {name: lost, groups: local.*, to: nowhere}\n" + catchAll,
			`unknown metabuf "nowhere"`},
		{"cycbuff as destination",
			buffers + "metabufs:\n  - {name: news, members: [default]}\n" +
				"rules:\n  - {name: default, groups: '*', to: default}\n",
			`names cycbuff "default"`},
		{"metabuf without active member",
			buffers + "metabufs:\n  - {name: default, members: [default]}\n  - {name: empty, members: []}\n" +
				"rules:\n  - {name: empty, groups: local.*, to: empty}\n" + catchAll,
			`metabuf "empty", which has no active member`},
		{"cycbuff in two metabufs",
			buffers + "metabufs:\n  - {name: default, members: [default]}\n  - {name: news, members: [default]}\n" +
				"rules:\n" + catchAll,
			`cycbuff "default" belongs to metabufs "default" and "news"`},
		{"member that is not a cycbuff",
			buffers + "metabufs:\n  - {name: default, members: [default, ghost]}\n" +
				"rules:\n" + catchAll,
			`metabuf "default" lists unknown cycbuff "ghost"`},
	} {
		writeStorageProposal(t, site, invalid.config)
		if out := controlTestCommand(t, binary, site, false, "storage", "sync"); !strings.Contains(out, invalid.want) {
			t.Errorf("%s: sync output %q; want %q", invalid.name, out, invalid.want)
		}
		active := filepath.Join(site, "storage.yaml")
		if err := os.WriteFile(active, []byte(invalid.config), 0600); err != nil {
			t.Fatal(err)
		}
		if out := controlTestCommand(t, binary, site, false, "reload"); !strings.Contains(out, invalid.want) {
			t.Errorf("%s: reload output %q; want %q", invalid.name, out, invalid.want)
		}
		if err := os.Remove(active); err != nil {
			t.Fatal(err)
		}
		const id = "<filed-after-rejected-config@example.net>"
		sendStorageTestArticle(t, binary, site, strings.Replace(id, "rejected", strings.ReplaceAll(invalid.name, " ", "-"), 1))
	}
	if out := controlTestCommand(t, binary, site, false, "storage", "rule", "set", "lost", "--groups", "local.*", "--to", "nowhere"); !strings.Contains(out, `unknown metabuf "nowhere"`) {
		t.Errorf("rule set accepted an unknown metabuf: %q", out)
	}
}
