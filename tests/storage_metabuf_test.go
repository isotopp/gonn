package tests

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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

// An operator stages an empty metabuf, adds cycbuffs to it as members, and
// adds a cycbuff without --metabuf, which gets a metabuf of its own name.
// Nothing changes until sync. Afterwards the buffer list groups the cycbuffs
// by metabuf, in configuration order, and an empty metabuf still appears.
func TestMetabufAndMemberStagingTakeEffectOnSync(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	defer startControlTestDaemon(t, binary, site)()
	configureIHAVEPeer(t, binary, site)
	control := func(args ...string) string { return controlTestCommand(t, binary, site, true, args...) }
	control("operator", "group", "add", "local.carried")

	if out := control("storage", "metabuf", "add", "zeta"); !strings.Contains(out, "zeta\tawaiting sync") {
		t.Fatalf("metabuf add output %q", out)
	}
	if out := control("storage", "buffer", "add", "zb", "--size", "64KiB", "--metabuf", "zeta"); !strings.Contains(out, "member of metabuf zeta") {
		t.Fatalf("buffer add --metabuf output %q", out)
	}
	control("storage", "buffer", "add", "za", "--size", "64KiB", "--metabuf", "zeta")
	if out := control("storage", "buffer", "add", "alpha", "--size", "64KiB"); !strings.Contains(out, "member of metabuf alpha") {
		t.Fatalf("buffer add without --metabuf output %q", out)
	}
	control("storage", "metabuf", "add", "spare")
	const before = "Metabuf\tMember\tCapacity\tWrite state\tRetained articles\n" +
		"default\tdefault\t1 GiB\tactive\t0\n"
	if out := control("storage", "buffer", "list"); out != before {
		t.Fatalf("buffer list before sync:\n%s\nwant:\n%s", out, before)
	}

	control("storage", "sync")
	const staged = "metabufs:\n" +
		"    - name: default\n      members:\n        - default\n" +
		"    - name: zeta\n      members:\n        - zb\n        - za\n" +
		"    - name: alpha\n      members:\n        - alpha\n" +
		"    - name: spare\n      members: []\n"
	if raw, err := os.ReadFile(filepath.Join(site, "storage.yaml")); err != nil || !strings.Contains(string(raw), staged) {
		t.Fatalf("storage.yaml lacks the staged metabufs:\n%s\n%v", raw, err)
	}
	control("storage", "rule", "set", "default", "--groups", "*", "--to", "zeta")
	control("storage", "sync")
	const filed = "<filed-in-staged-metabuf@example.net>"
	sendStorageTestArticle(t, binary, site, filed)
	control("storage", "buffer", "retire", "default")

	const after = "Metabuf\tMember\tCapacity\tWrite state\tRetained articles\n" +
		"default\tdefault\t1 GiB\tretired, ready for removal\t0\n" +
		"zeta\tzb\t64 KiB\tactive\t1\n" +
		"zeta\tza\t64 KiB\tactive\t0\n" +
		"alpha\talpha\t64 KiB\tactive\t0\n" +
		"spare\t-\t-\t-\t-\n"
	if out := control("storage", "buffer", "list"); out != after {
		t.Fatalf("buffer list after sync:\n%s\nwant:\n%s", out, after)
	}
}

// A metabuf can be removed only once it has no members and no rule names
// it, and the removal takes effect on sync.
func TestMetabufRemovalRequiresNoMembersAndNoRules(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	defer startControlTestDaemon(t, binary, site)()
	refused := func(want string, args ...string) {
		t.Helper()
		if out := controlTestCommand(t, binary, site, false, args...); !strings.Contains(out, want) {
			t.Fatalf("gonn %v output %q; want %q", args, out, want)
		}
	}
	control := func(args ...string) string { return controlTestCommand(t, binary, site, true, args...) }

	refused(`metabuf "default" still has members default`, "storage", "metabuf", "remove", "default")
	refused(`unknown metabuf "ghost"`, "storage", "metabuf", "remove", "ghost")
	control("storage", "metabuf", "add", "spare")
	refused(`metabuf "spare" is already configured`, "storage", "metabuf", "add", "spare")
	control("storage", "metabuf", "add", "doomed")
	control("storage", "sync")

	// A rule can only be staged for a metabuf with an active member, so a
	// rule naming an empty metabuf comes from a hand-edited proposal.
	writeStorageProposal(t, site, "buffers:\n  - {name: default, size: 1 GiB}\n"+
		"metabufs:\n  - {name: default, members: [default]}\n  - {name: spare, members: []}\n  - {name: doomed, members: []}\n"+
		"rules:\n  - {name: spare-rule, groups: local.*, to: spare}\n  - {name: default, groups: '*', to: default}\n")
	refused(`storage rule "spare-rule" names metabuf "spare"`, "storage", "metabuf", "remove", "spare")
	control("storage", "rule", "remove", "spare-rule")

	if out := control("storage", "metabuf", "remove", "doomed"); !strings.Contains(out, "doomed\tremoval awaiting sync") {
		t.Fatalf("metabuf remove output %q", out)
	}
	if out := control("storage", "buffer", "list"); !strings.Contains(out, "doomed\t") {
		t.Fatalf("metabuf removed before sync:\n%s", out)
	}
	control("storage", "sync")
	const after = "Metabuf\tMember\tCapacity\tWrite state\tRetained articles\n" +
		"default\tdefault\t1 GiB\tactive\t0\n" +
		"spare\t-\t-\t-\t-\n"
	if out := control("storage", "buffer", "list"); out != after {
		t.Fatalf("buffer list after sync:\n%s\nwant:\n%s", out, after)
	}
	if raw, err := os.ReadFile(filepath.Join(site, "storage.yaml")); err != nil || strings.Contains(string(raw), "doomed") {
		t.Fatalf("storage.yaml still lists the removed metabuf:\n%s\n%v", raw, err)
	}
}

// buffer add --metabuf refuses a metabuf the proposal does not have. Without
// --metabuf, a cycbuff joins an existing metabuf of its own name as its last
// member instead of creating a second one.
func TestBufferAddChoosesItsMetabuf(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	defer startControlTestDaemon(t, binary, site)()
	control := func(args ...string) string { return controlTestCommand(t, binary, site, true, args...) }

	if out := controlTestCommand(t, binary, site, false, "storage", "buffer", "add", "news1", "--size", "64KiB", "--metabuf", "news"); !strings.Contains(out, `unknown metabuf "news"`) {
		t.Fatalf("buffer add accepted an unknown metabuf: %q", out)
	}
	if _, err := os.Stat(filepath.Join(site, "storage-proposed.yaml")); !os.IsNotExist(err) {
		t.Fatalf("refused buffer add staged a proposal: %v", err)
	}
	control("storage", "metabuf", "add", "news")
	control("storage", "buffer", "add", "news1", "--size", "64KiB", "--metabuf", "news")
	if out := control("storage", "buffer", "add", "news", "--size", "64KiB"); !strings.Contains(out, "member of metabuf news") {
		t.Fatalf("same-named buffer did not join its metabuf: %q", out)
	}
	control("storage", "sync")
	const after = "Metabuf\tMember\tCapacity\tWrite state\tRetained articles\n" +
		"default\tdefault\t1 GiB\tactive\t0\n" +
		"news\tnews1\t64 KiB\tactive\t0\n" +
		"news\tnews\t64 KiB\tactive\t0\n"
	if out := control("storage", "buffer", "list"); out != after {
		t.Fatalf("buffer list after sync:\n%s\nwant:\n%s", out, after)
	}
}

// A metabuf removed by a sync takes its recorded turn and ring horizon with
// it. Added again under the same name, it starts with a fresh turn in its
// new member and a horizon of zero, so the old horizon cannot drain the new
// members' articles.
func TestRemovedMetabufStartsAfreshWhenAddedAgain(t *testing.T) {
	t.Parallel()
	f := newRingFixture(t)
	control := func(args ...string) string { return controlTestCommand(t, f.binary, f.site, true, args...) }
	f.file(0, 30)
	control("operator", "expire")
	if out := control("stats"); strings.Contains(out, "storage metabuf ring horizon: 0\n") {
		t.Fatalf("ring has no horizon before its removal:\n%s", out)
	}

	control("storage", "rule", "set", "default", "--groups", "*", "--to", "default")
	control("storage", "sync")
	for _, member := range []string{"small", "large", "medium"} {
		control("storage", "buffer", "retire", member)
		control("storage", "buffer", "drain", member)
		control("storage", "buffer", "remove", member)
	}
	control("storage", "metabuf", "remove", "ring")
	control("storage", "sync")

	control("storage", "metabuf", "add", "ring")
	control("storage", "buffer", "add", "fresh", "--size", "64KiB", "--metabuf", "ring")
	control("storage", "sync")
	out := control("stats")
	for _, want := range []string{"storage metabuf ring horizon: 0\n", "storage metabuf ring current member: fresh\n"} {
		if !strings.Contains(out, want) {
			t.Fatalf("stats after re-adding ring lack %q:\n%s", want, out)
		}
	}
}
