package tests

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gonn/internal/metadata"
)

// A site gets the group junk without a restart. What is in it is not offered to
// a peer that subscribes to everything and to junk by name.
func TestJunkIsSwitchedOnAndNotRelayed(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	fixture := newDownstreamFixture(t, false, nil)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
	setDownstream(t, binary, site, fixture.address, "--tls-ca", fixture.ca)
	for _, list := range []string{"limit", "request"} {
		runSubscriptionCLI(t, binary, site, true, list, "down", "*,junk,alt.unknown")
	}
	in, reader := dialIHAVEPeer(t, binary, site)
	defer in.Close()
	offer := func(id, newsgroups string, code int) {
		t.Helper()
		offerArticle(t, in, reader, id, ihaveArticle(id, newsgroups, time.Now(), "", "fixture\r\n"), code)
	}

	offer("<off@example.net>", "alt.unknown", 437)
	if out := controlTestCommand(t, binary, site, false, "config", "set", "articles.junk", "true"); !strings.Contains(out, "no metabuf junk") {
		t.Errorf("junk without a buffer: %s", out)
	}
	controlTestCommand(t, binary, site, true, "storage", "buffer", "add", "junk", "--size", "1MiB")
	controlTestCommand(t, binary, site, true, "storage", "sync")
	offer("<still-off@example.net>", "alt.unknown", 437)
	controlTestCommand(t, binary, site, true, "config", "set", "articles.junk", "true")
	offer("<unknown@example.net>", "alt.unknown", 235)
	offer("<junk@example.net>", "junk", 235)
	controlTestCommand(t, binary, site, true, "group", "add", "alt.unknown")
	offer("<created@example.net>", "alt.unknown", 235)
	// The peer gets the articles in order, so nothing went before this one.
	if event := fixture.receive(t); event.kind != "article" || event.id != "<created@example.net>" {
		t.Errorf("the peer got %s %s, %v", event.kind, event.id, event.err)
	}
	waitDownstreamQueueEmpty(t, site)
	if stats := controlTestCommand(t, binary, site, true, "stats"); !strings.Contains(stats, "\narticles junk: 2\n") || !strings.Contains(stats, "articles accepted: 1\n") {
		t.Errorf("stats:\n%s", stats)
	}
	controlTestCommand(t, binary, site, true, "config", "set", "articles.junk", "false")
	offer("<off-again@example.net>", "sci.unknown", 437)
}

// An existing site gets junk with one command and loses it with another, without
// a restart. A command that is refused, or fails halfway, changes nothing.
func TestGroupJunkEnableAndDisable(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	siteDir := shortControlTestDir(t)
	initControlTestSite(t, binary, siteDir)
	t.Cleanup(sync.OnceFunc(startControlTestDaemon(t, binary, siteDir)))
	configureIHAVEPeer(t, binary, siteDir)
	in, reader := dialIHAVEPeer(t, binary, siteDir)
	defer in.Close()
	offer := func(id string, code int) {
		t.Helper()
		offerArticle(t, in, reader, id, ihaveArticle(id, "alt.unknown", time.Now(), "", "fixture\r\n"), code)
	}
	gonn := func(args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, siteDir, true, args...)
	}
	refused := func(want string, args ...string) {
		t.Helper()
		if out := controlTestCommand(t, binary, siteDir, false, append([]string{"group", "junk", "enable"}, args...)...); !strings.Contains(out, want) {
			t.Errorf("group junk enable %q: %s; want %q", args, out, want)
		}
		if _, err := os.Stat(filepath.Join(siteDir, "storage", "junk.cycbuff")); !os.IsNotExist(err) {
			t.Errorf("a refused command left the buffer: %v", err)
		}
		if out := gonn("storage", "buffer", "list"); strings.Contains(out, "junk") {
			t.Errorf("a refused command left storage changed:\n%s", out)
		}
		if out := gonn("config", "show"); !strings.Contains(out, "\n  junk: false\n") {
			t.Errorf("a refused command switched junk on:\n%s", out)
		}
	}

	offer("<before@example.net>", 437)
	refused("above disk.min-free (GONN_MIN_FREE)", "--size", "1000000000GiB")
	gonn("storage", "metabuf", "add", "other")
	refused("staged", "--size", "1MiB")
	gonn("storage", "metabuf", "remove", "other")
	// The key that others can read stops the change of site.yaml, after the
	// buffer is made.
	key := filepath.Join(siteDir, "tls", "key.pem")
	if err := os.Chmod(key, 0644); err != nil {
		t.Fatal(err)
	}
	refused("key.pem", "--size", "1MiB")
	if err := os.Chmod(key, 0600); err != nil {
		t.Fatal(err)
	}

	if out := gonn("group", "junk", "enable", "--size", "1MiB"); out != "made buffer junk of 1 MiB\nupdated articles.junk\n" {
		t.Errorf("group junk enable printed %q", out)
	}
	offer("<on@example.net>", 235)
	out := gonn("group", "junk", "disable")
	if !strings.HasPrefix(out, "updated articles.junk\nkept buffer junk of 1 MiB; ") {
		t.Errorf("group junk disable printed %q", out)
	}
	offer("<off@example.net>", 437)
	if out := gonn("group", "junk", "enable"); out != "use buffer junk of 1 MiB\nupdated articles.junk\n" {
		t.Errorf("group junk enable with a buffer printed %q", out)
	}
	offer("<on-again@example.net>", 235)

	// The commands that disable names give the space back.
	out = gonn("group", "junk", "disable")
	commands := 0
	for line := range strings.SplitSeq(out, "\n") {
		if command, ok := strings.CutPrefix(line, "  gonn "); ok {
			gonn(strings.Fields(command)...)
			commands++
		}
	}
	if _, err := os.Stat(filepath.Join(siteDir, "storage", "junk.cycbuff")); commands != 3 || !os.IsNotExist(err) {
		t.Errorf("after the %d commands of\n%sthe buffer is still there: %v", commands, out, err)
	}
	if out := gonn("group", "junk", "disable"); out != "updated articles.junk\n" {
		t.Errorf("group junk disable without a buffer printed %q", out)
	}
}

// A variable beats site.yaml, and both commands say so. A site that carries a
// group junk cannot switch the other on.
func TestGroupJunkNamesWhatOverridesIt(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	siteDir := shortControlTestDir(t)
	initControlTestSite(t, binary, siteDir)
	setDaemonEnv(t, "GONN_ARTICLES_JUNK", "true")
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, siteDir))
	t.Cleanup(stop)
	const override = "updated articles.junk in site.yaml; GONN_ARTICLES_JUNK still sets the value in use\n"
	if out := controlTestCommand(t, binary, siteDir, true, "group", "junk", "enable", "--size", "1MiB"); out != "made buffer junk of 1 MiB\n"+override {
		t.Errorf("group junk enable printed %q", out)
	}
	// Junk is still on, so its buffer is no spare one.
	if out := controlTestCommand(t, binary, siteDir, true, "group", "junk", "disable"); out != override {
		t.Errorf("group junk disable printed %q", out)
	}
	stop()

	if err := os.WriteFile(filepath.Join(siteDir, "groups.yaml"), []byte("groups:\n  - name: junk\n    moderated: false\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(startControlTestDaemon(t, binary, siteDir))
	if out := controlTestCommand(t, binary, siteDir, false, "group", "junk", "enable"); !strings.Contains(out, "the site carries a group called junk; remove it first") {
		t.Errorf("group junk enable on a site with a group junk: %s", out)
	}
}

// What gonn counted for unknown groups is there after a restart, although the
// table is written only once a minute.
func TestUnknownGroupsAreCountedOverARestart(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	for round := range 2 {
		stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
		t.Cleanup(stop)
		if round == 0 {
			configureIHAVEPeer(t, binary, site)
		}
		in, reader := dialIHAVEPeer(t, binary, site)
		defer in.Close()
		for i := range 2 {
			id := fmt.Sprintf("<%d.%d@example.net>", round, i)
			offerArticle(t, in, reader, id, ihaveArticle(id, "alt.unknown", time.Now(), "", "fixture\r\n"), 437)
		}
		stop()
	}
	store, err := metadata.Open(t.Context(), filepath.Join(site, "storage", metadata.Filename))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	list, err := store.UnknownGroups(t.Context())
	if err != nil || len(list) != 1 || list[0].Name != "alt.unknown" || list[0].Articles != 4 || len(list[0].Authors) != 1 || list[0].MessageID != "<1.1@example.net>" {
		t.Errorf("stored %+v, %v", list, err)
	}
}
