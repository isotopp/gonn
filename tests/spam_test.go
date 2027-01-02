package tests

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/spamfilter"
)

// The modes of the spam filter and the setting of a peer take effect without a
// restart, and gonn stats counts what is dropped.
func TestSpamFilterIsSetLive(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	t.Cleanup(startControlTestDaemon(t, binary, site))
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
	in, reader := dialIHAVEPeer(t, binary, site)
	defer in.Close()
	expect := func(name, accepted, dropped string) {
		t.Helper()
		id := "<" + name + "@example.net>"
		offerArticle(t, in, reader, id, ihaveArticle(id, "local.carried,alt.a,alt.b", time.Now(), "", "fixture\r\n"), 235)
		if stats := controlTestCommand(t, binary, site, true, "stats"); !strings.Contains(stats, "articles accepted: "+accepted+"\n") ||
			!strings.Contains(stats, "articles spam: "+dropped+"\n") {
			t.Errorf("%s: want %s accepted and %s dropped:\n%s", name, accepted, dropped, stats)
		}
	}

	controlTestCommand(t, binary, site, true, "config", "set", "spam.crosspost-limit", "2")
	expect("reported", "1", "0")
	if out := controlTestCommand(t, binary, site, true, "spam", "mode", "crosspost", "drop"); out != "made buffer spam of 64 MiB\nupdated spam.crosspost\n" {
		t.Errorf("spam mode drop printed %q", out)
	}
	expect("dropped", "1", "1")
	if stats := controlTestCommand(t, binary, site, true, "stats"); !strings.Contains(stats, "articles spam reported: 1\n") {
		t.Errorf("stats lack the reported article:\n%s", stats)
	}
	if out := controlTestCommand(t, binary, site, true, "spam", "status"); out != `CHECK      MODE    LAST DAY       LAST WEEK      LIMITS
crosspost  drop    2 (1 dropped)  2 (1 dropped)  spam.crosspost-limit 2
binary     report  0              0              none
body       report  0              0              spam.body-limit 5, spam.body-followup-limit 10
sender     report  0              0              spam.sender-limit 20
host       report  0              0              spam.host-limit 20
hits of your rules: 0 in the last day, 0 in the last week
moderated groups: exempt
groups that take binaries: those with binaries as a part of their name
` {
		t.Errorf("status:\n%s", out)
	}
	controlTestCommand(t, binary, site, true, "peer", "spam", "upstream", "report")
	expect("only-reported", "2", "1")
	controlTestCommand(t, binary, site, true, "peer", "spam", "upstream", "check")
	expect("dropped-again", "2", "2")

	for _, bad := range [][]string{{"crosspost", "on"}, {"other", "drop"}} {
		if out := controlTestCommand(t, binary, site, false, "spam", "mode", bad[0], bad[1]); !strings.Contains(out, "report or drop") && !strings.Contains(out, "the checks are crosspost, binary") {
			t.Errorf("spam mode %q: %s", bad, out)
		}
	}
}

// An existing site gets the buffer of the group spam with the first check that is
// set to drop. A command that is refused, or fails halfway, changes nothing.
func TestTheFirstDropMakesTheBuffer(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	siteDir := shortControlTestDir(t)
	initControlTestSite(t, binary, siteDir)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, siteDir))
	t.Cleanup(stop)
	gonn := func(args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, siteDir, true, args...)
	}
	buffer := filepath.Join(siteDir, "storage", "spam.cycbuff")
	refused := func(want string, args ...string) {
		t.Helper()
		if out := controlTestCommand(t, binary, siteDir, false, args...); !strings.Contains(out, want) {
			t.Errorf("%q: %s; want %q", args, out, want)
		}
		if _, err := os.Stat(buffer); !os.IsNotExist(err) {
			t.Errorf("%q left the buffer: %v", args, err)
		}
		if out := gonn("storage", "buffer", "list"); strings.Contains(out, "spam") {
			t.Errorf("%q left storage changed:\n%s", args, out)
		}
		if out := gonn("spam", "status"); strings.Contains(out, "drop") {
			t.Errorf("%q set a check to drop:\n%s", args, out)
		}
	}
	drop := []string{"spam", "mode", "binary", "drop", "--yes"}

	refused("use gonn spam mode binary drop, which makes the buffer", "config", "set", "spam.binary", "drop")
	gonn("storage", "metabuf", "add", "other")
	refused("staged", drop...)
	refused("staged", "spam", "rule", "add", "casino", "--field", "subject", "--pattern", "casino", "--action", "drop")
	gonn("storage", "metabuf", "remove", "other")
	// The daemon finds the error in the rule after the buffer is made.
	refused("not a regular expression", "spam", "rule", "add", "casino", "--field", "subject", "--pattern", "a(b", "--action", "drop")
	if out := gonn("spam", "rule", "list"); out != "there are no rules\n" {
		t.Errorf("the refused commands left a rule: %s", out)
	}
	// The key that others can read stops the change of site.yaml, after the
	// buffer is made.
	key := filepath.Join(siteDir, "tls", "key.pem")
	if err := os.Chmod(key, 0644); err != nil {
		t.Fatal(err)
	}
	refused("key.pem", drop...)
	if err := os.Chmod(key, 0600); err != nil {
		t.Fatal(err)
	}
	stop()
	setDaemonEnv(t, "GONN_MIN_FREE", "1000000GiB")
	stop = sync.OnceFunc(startControlTestDaemon(t, binary, siteDir))
	t.Cleanup(stop)
	refused("too little space for a buffer of 64 MiB", drop...)
	stop()
	setDaemonEnv(t, "GONN_MIN_FREE", "1GiB")

	// A site that carries a group spam keeps it, and has no copies.
	groupFile := filepath.Join(siteDir, "groups.yaml")
	if err := os.WriteFile(groupFile, []byte("groups:\n  - name: spam\n    moderated: false\n"), 0600); err != nil {
		t.Fatal(err)
	}
	stop = sync.OnceFunc(startControlTestDaemon(t, binary, siteDir))
	t.Cleanup(stop)
	if out := gonn(drop...); out != "updated spam.binary\nthe site carries a group called spam, so gonn keeps no copies of dropped articles\n" {
		t.Errorf("spam mode with a group spam printed %q", out)
	}
	if _, err := os.Stat(buffer); !os.IsNotExist(err) {
		t.Errorf("a site with a group spam has the buffer: %v", err)
	}
	gonn("config", "set", "spam.crosspost", "drop")
	gonn("group", "remove", "spam")

	if out := gonn(drop...); out != "made buffer spam of 64 MiB\nupdated spam.binary\n" {
		t.Errorf("spam mode drop printed %q", out)
	}
	if out := gonn(drop...); out != "updated spam.binary\n" {
		t.Errorf("spam mode drop with a buffer printed %q", out)
	}
	gonn("config", "set", "spam.crosspost", "drop")
}

// A copy in spam is not offered to a peer that subscribes to everything and to
// spam by name.
func TestDroppedArticlesAreNotRelayed(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	fixture := newDownstreamFixture(t, false, nil)
	t.Cleanup(startControlTestDaemon(t, binary, site))
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
	controlTestCommand(t, binary, site, true, "config", "set", "spam.crosspost-limit", "1")
	controlTestCommand(t, binary, site, true, "spam", "mode", "crosspost", "drop", "--yes")
	setDownstream(t, binary, site, fixture.address, "--tls-ca", fixture.ca)
	for _, list := range []string{"limit", "request"} {
		runSubscriptionCLI(t, binary, site, true, list, "down", "*,spam,local.carried")
	}
	in, reader := dialIHAVEPeer(t, binary, site)
	defer in.Close()
	for _, article := range [][2]string{{"<dropped@example.net>", "local.carried,spam"}, {"<good@example.net>", "local.carried"}} {
		offerArticle(t, in, reader, article[0], ihaveArticle(article[0], article[1], time.Now(), "", "fixture\r\n"), 235)
	}
	// The peer gets the articles in order, so nothing went before this one.
	if event := fixture.receive(t); event.kind != "article" || event.id != "<good@example.net>" {
		t.Errorf("the peer got %s %s, %v", event.kind, event.id, event.err)
	}
	waitDownstreamQueueEmpty(t, site)
	if out := controlTestCommand(t, binary, site, true, "storage", "buffer", "list"); !strings.HasSuffix(out, "spam\tspam\t64 MiB\tactive\t1\n") {
		t.Errorf("the buffer of spam does not have the copy:\n%s", out)
	}
}

// A drop that was set by hand while the group spam has no buffer takes effect. The
// reload and each start say that no copies are kept, and which command helps.
func TestADropSetByHandWithoutABuffer(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	siteDir := shortControlTestDir(t)
	initControlTestSite(t, binary, siteDir)
	var log *daemonLog
	start := func() (stop func()) {
		log = &daemonLog{}
		process, stopped := startLoggedControlTestProcess(t, binary, siteDir, io.MultiWriter(os.Stderr, log))
		return sync.OnceFunc(func() { stopControlTestProcess(t, process, stopped) })
	}
	stop := start()
	t.Cleanup(func() { stop() })
	gonn := func(args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, siteDir, true, args...)
	}
	const (
		message = "WARN the spam filter drops articles without keeping copies in the group spam"
		reason  = "article storage has no metabuf spam with an active buffer"
	)
	reload := func(command string) {
		t.Helper()
		want := "reloaded site configuration\n"
		if command != "" {
			want += "warning: gonn keeps no copies of dropped articles: " + reason + "; use " + command + ", which makes the buffer\n"
		}
		if out := gonn("reload"); out != want {
			t.Errorf("reload printed %q; want %q", out, want)
		}
	}
	logged := func(want ...string) {
		t.Helper()
		waitLogged(t, log, message, len(want))
		var lines []string
		for _, command := range want {
			lines = append(lines, message+` reason="`+reason+`" command="`+command+`"`)
		}
		if got := matchingLines(log, message); !slices.Equal(got, lines) {
			t.Errorf("logged %q; want %q", got, lines)
		}
	}
	rules := func(text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(siteDir, "spam-rules.yaml"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const mode, rule = "gonn spam mode binary drop", "gonn spam rule set casino --action drop"

	reload("")
	rules("rules:\n  - {name: over, field: subject, pattern: x, action: drop, until: 2020-01-31}\n  - {name: casino, field: subject, pattern: casino, action: drop}\n")
	reload(rule)
	editSiteConfig(t, siteDir, func(cfg *site.Config) { cfg.Spam.Binary = spamfilter.Drop })
	reload(mode)
	logged(rule, mode)
	stop()
	stop = start()
	gonn("stats")
	logged(mode)
	if out := gonn(append(strings.Fields(mode)[1:], "--yes")...); !strings.HasPrefix(out, "made buffer spam of 64 MiB\n") {
		t.Errorf("%s printed %q", mode, out)
	}
	reload("")
	logged(mode)
}
