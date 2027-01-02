package tests

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/metadata"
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

// The junk list works from the command to the answer of the peer, over a change
// by hand, a damaged file and a restart.
func TestGroupJunkListCommands(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(func() { stop() })
	configureIHAVEPeer(t, binary, site)
	gonn := func(want string, args ...string) {
		t.Helper()
		if got := controlTestCommand(t, binary, site, true, args...); got != want {
			t.Errorf("gonn %q printed\n%swant\n%s", args, got, want)
		}
	}
	refused := func(want string, args ...string) {
		t.Helper()
		if got := controlTestCommand(t, binary, site, false, args...); !strings.Contains(got, want) {
			t.Errorf("gonn %q printed %q; want %q", args, got, want)
		}
	}
	controlTestCommand(t, binary, site, true, "storage", "buffer", "add", "junk", "--size", "1MiB")
	controlTestCommand(t, binary, site, true, "storage", "sync")
	controlTestCommand(t, binary, site, true, "config", "set", "articles.junk", "true")
	controlTestCommand(t, binary, site, true, "group", "add", "alt.spam.carried")
	in, reader := dialIHAVEPeer(t, binary, site)
	defer func() { in.Close() }()
	number := 0
	offer := func(newsgroups string, code int) {
		t.Helper()
		number++
		id := fmt.Sprintf("<%d@example.net>", number)
		offerArticle(t, in, reader, id, ihaveArticle(id, newsgroups, time.Now(), "", "fixture\r\n"), code)
	}

	gonn("the junk list is empty\n", "group", "junk", "list")
	gonn("", "group", "junk", "list", "--as-subscription")
	offer("alt.spam.a", 235)
	gonn("added alt.spam.*\nadded sci.odd\nunknown groups no longer counted: 1\ncarried groups that match and stay as they are: 1, such as alt.spam.carried\n",
		"group", "junk", "add", "alt.spam.*,sci.odd")
	offer("alt.spam.a", 437)
	offer("alt.spam.a,alt.other", 235)
	offer("alt.spam.carried", 235)
	gonn("nothing to add, the junk list has that already\n", "group", "junk", "add", "sci.odd")
	gonn("alt.spam.*\nsci.odd\n", "group", "junk", "list")
	gonn("{\n  \"patterns\": [\n    \"alt.spam.*\",\n    \"sci.odd\"\n  ]\n}\n", "group", "junk", "list", "--output", "json")
	gonn("!alt.spam.*,!sci.odd,alt.spam.carried\n", "group", "junk", "list", "--as-subscription")
	gonn("{\n  \"subscription\": \"!alt.spam.*,!sci.odd,alt.spam.carried\"\n}\n", "group", "junk", "list", "--as-subscription", "--output", "json")
	refused("invalid group pattern", "group", "junk", "add", "alt.fine", "alt..x")
	refused("not on the junk list", "group", "junk", "remove", "sci.odd", "alt.fine")

	path := filepath.Join(site, "junk-groups.txt")
	writeFile(t, path, "# mine\nalt.spam.*\nmisc.x\n")
	refused("has changes that are not loaded yet; run gonn reload", "group", "junk", "add", "alt.fine")
	writeFile(t, path, "alt..x\n")
	refused("line 1 of the junk list", "reload")
	offer("sci.odd", 437) // The old list stays in use.
	writeFile(t, path, "# mine\nalt.spam.*\nmisc.x\n")
	gonn("reloaded site configuration\n", "reload")
	offer("sci.odd", 235)
	offer("misc.x", 437)
	gonn("removed misc.x\n", "group", "junk", "remove", "misc.x")
	offer("misc.x", 235)
	if data, err := os.ReadFile(path); err != nil || string(data) != "# mine\nalt.spam.*\n" {
		t.Errorf("file %q, %v", data, err)
	}

	// What is on the list by hand dismisses the newgroups that wait, as add does.
	newgroups := func(want string) {
		t.Helper()
		got := ""
		for line := range strings.Lines(controlTestCommand(t, binary, site, true, "group", "control", "list")) {
			if _, name, ok := strings.Cut(line, "\tnewgroup "); ok {
				name, _, _ = strings.Cut(name, "\t")
				got += name + " "
			}
		}
		if got != want {
			t.Errorf("newgroups wait for %q; want %q", got, want)
		}
	}
	for _, name := range []string{"odd.a", "odd.b", "odd.c"} {
		number++
		id := fmt.Sprintf("<%d@example.net>", number)
		offerArticle(t, in, reader, id, ihaveArticle(id, name, time.Now(), "Control: newgroup "+name+"\r\n", "fixture\r\n"), 235)
	}
	newgroups("odd.a odd.b odd.c ")
	writeFile(t, path, "# mine\nalt.spam.*\nodd.a\n")
	gonn("reloaded site configuration\n", "reload")
	newgroups("odd.b odd.c ")
	stop()
	writeFile(t, path, "# mine\nalt.spam.*\nodd.a\nodd.b\n")

	stop = sync.OnceFunc(startControlTestDaemon(t, binary, site))
	newgroups("odd.c ")
	in.Close()
	in, reader = dialIHAVEPeer(t, binary, site)
	offer("alt.spam.a", 437)
	gonn("added *\n* covers every group that the site does not carry; without exceptions, gonn proposes no group any more\n"+
		"unknown groups no longer counted: 3\ncarried groups that match and stay as they are: 1, such as alt.spam.carried\nnewgroups dismissed: 1\n", "group", "junk", "add", "*")
	offer("news.any", 437)
	controlTestCommand(t, binary, site, true, "group", "add", "news.any")
	offer("news.any", 235)
}

// From an article and a newgroup of strangers to the list, the number in the
// stats, and a group that is added by hand.
func TestGroupUnknownList(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(func() { stop() })
	configureIHAVEPeer(t, binary, site)
	gonn := func(args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, site, true, args...)
	}
	wantCount := func(want int) {
		t.Helper()
		if got := gonn("stats"); !strings.Contains(got, fmt.Sprintf("\ngroup proposals: %d\n", want)) {
			t.Errorf("the stats do not have %d proposals:\n%s", want, got)
		}
	}
	gonn("config", "set", "articles.junk", "false")
	in, reader := dialIHAVEPeer(t, binary, site)
	offerArticle(t, in, reader, "<new@example.net>", ihaveArticle("<new@example.net>", "alt.new", time.Now(), "Control: newgroup alt.new moderated\r\n", "fixture\r\n"), 437)
	offerArticle(t, in, reader, "<by@example.net>", ihaveArticle("<by@example.net>", "alt.new", time.Now(), "Control: newgroup alt.by moderated\r\n", "fixture\r\n"), 437)
	offerArticle(t, in, reader, "<de@example.net>", ihaveArticle("<de@example.net>", "de.new", time.Now(), "", "fixture\r\n"), 437)

	const alt = "\n  default: create, since a newgroup waits for review\n  newgroup: "
	const want = "proposals: 2\nalt.by" + alt + "<by@example.net> moderated, unsigned\nalt.new" + alt + "<new@example.net> moderated, unsigned\n"
	if got := gonn("group", "unknown", "list"); got != want {
		t.Errorf("listed\n%swant\n%s", got, want)
	}
	if got := gonn("group", "unknown", "list", "--all"); !strings.HasPrefix(got, want+"de.new (no proposal yet)\n  default: junk, since the key for de.") {
		t.Errorf("listed with --all\n%s", got)
	}
	wantCount(2)

	gonn("group", "add", "alt.new")
	if got := gonn("group", "unknown", "list", "--output", "json"); !strings.Contains(got, `"proposal_count": 1,`) || strings.Contains(got, "alt.new") {
		t.Errorf("after an add\n%s", got)
	}
	gonn("group", "control", "approve", "<by@example.net>")
	if got := gonn("group", "list"); !strings.Contains(got, "alt.by\tmoderated (wrapped)\n") {
		t.Errorf("after the approval\n%s", got)
	}
	if got := gonn("group", "unknown", "list"); got != "proposals: 0\n" {
		t.Errorf("in the end\n%s", got)
	}
	wantCount(0)
}

// From the first article of strangers to each decision, with a reader who is
// connected all the time.
func TestGroupUnknownDecisions(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	t.Cleanup(sync.OnceFunc(startControlTestDaemon(t, binary, site)))
	configureIHAVEPeer(t, binary, site)
	gonn := func(args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, site, true, args...)
	}
	prints := func(want string, args ...string) {
		t.Helper()
		if got := gonn(args...); got != want {
			t.Errorf("gonn %q printed\n%swant\n%s", args, got, want)
		}
	}
	refused := func(want string, args ...string) {
		t.Helper()
		if got := controlTestCommand(t, binary, site, false, args...); !strings.Contains(got, want) {
			t.Errorf("gonn %q printed %q; want %q", args, got, want)
		}
	}
	proposed := func(want string) {
		t.Helper()
		var names []string
		for line := range strings.Lines(gonn("group", "unknown", "list")) {
			if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "proposals: ") {
				names = append(names, strings.TrimSpace(line))
			}
		}
		if got := strings.Join(names, " "); got != want {
			t.Errorf("proposed are %q; want %q", got, want)
		}
	}
	secret := filepath.Join(t.TempDir(), "password")
	writeFile(t, secret, "fixture-reader\n")
	gonn("reader", "add", "reader-fixture", "--groups", "*", "--password-file", secret)
	gonn("config", "set", "reader.enabled", "true")
	gonn("group", "junk", "enable", "--size", "1MiB")
	conn, read := connectReaderFixture(t, site, transitTestAddress(t, gonn("stats"), "NNTP implicit TLS"), false)
	defer conn.Close()
	readerFixtureAuth(t, conn, read, "reader-fixture", "fixture-reader", 281)

	in, reader := dialIHAVEPeer(t, binary, site)
	defer in.Close()
	number := 0
	offer := func(group, headers string, code int) {
		t.Helper()
		number++
		id := fmt.Sprintf("<%d@example.net>", number)
		raw := strings.Replace(ihaveArticle(id, group, time.Now(), headers, "fixture\r\n"), "poster@", fmt.Sprintf("poster%d@", number%2), 1)
		offerArticle(t, in, reader, id, raw, code)
	}
	newgroup := func(group, state string) {
		t.Helper()
		offer(group, "Control: newgroup "+group+state+"\r\n", 235)
	}
	for _, group := range []string{"alt.new", "uk.a", "odd.a", "sci.once"} {
		for range 3 {
			offer(group, "", 235)
		}
	}
	newgroup("alt.told", " moderated")
	newgroup("uk.b", "")
	newgroup("odd", "")
	newgroup("odd.b", "")
	newgroup("sci.junked", "")
	proposed("alt.new alt.told odd odd.a odd.b sci.junked sci.once uk.a uk.b")

	refused("the review needs a terminal", "group", "unknown", "review")
	refused("gonn group add", "group", "unknown", "create", "alt.new", "alt.never")
	browseResponse(t, conn, read, "GROUP alt.new", "411")
	prints("created alt.new\ncreated alt.told, moderated\n", "group", "unknown", "create", "alt.new", "alt.told")
	// Without an address for submissions, nobody can post in a moderated group.
	gonn("group", "add", "alt.zadded", "--moderated")
	checkBrowseLines(t, conn, read, "LIST ACTIVE alt.*", "215", "alt.new 0 1 y", "alt.told 0 1 n", "alt.zadded 0 1 n")
	offer("alt.new", "", 235)
	// The articles from before stay in junk.
	browseResponse(t, conn, read, "GROUP alt.new", "211 1 1 1")

	prints("created uk.a\ncreated uk.b\n", "group", "unknown", "create", "--like", "uk.a")
	checkBrowseLines(t, conn, read, "LIST ACTIVE uk.*", "215", "uk.a 0 1 y", "uk.b 0 1 y")

	refused("the key for ", "group", "unknown", "create", "--like", "sci.once")
	prints("added sci.junked\nadded sci.once\nunknown groups no longer counted: 1\nnewgroups dismissed: 1\n", "group", "unknown", "junk", "sci.junked", "sci.once")
	offer("sci.once", "", 437)
	proposed("odd odd.a odd.b")
	prints("added odd.*\nadded odd\nunknown groups no longer counted: 1\nnewgroups dismissed: 2\n", "group", "unknown", "junk", "--hierarchy", "odd.a")
	offer("odd.other", "", 437)
	proposed("")
	if got := gonn("group", "control", "list"); strings.Contains(got, "newgroup") {
		t.Errorf("newgroups still wait:\n%s", got)
	}
	prints("alt.new: the site carries the group already\n", "group", "unknown", "create", "alt.new")
}
