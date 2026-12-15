package tests

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The post limits of a running site (US-06 of the moderated groups epic):
// two sessions of one account share its limit, gonn reader limit and a
// reload change it for the open sessions without resetting the count, and
// the refusals show in gonn stats. The window, the 441 text and the
// moderated limit have package tests.
func TestPostLimitOfTwoSessions(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	defer startControlTestDaemon(t, binary, site)()
	control := func(args ...string) string { return controlTestCommand(t, binary, site, true, args...) }
	if show := control("config", "show"); !strings.Contains(show, "  posts-per-hour: 60\n  moderated-posts-per-hour: 10\n") {
		t.Fatalf("a new site lacks the default post limits:\n%s", show)
	}
	control("config", "set", "path-identity", "submit.example.net")
	control("group", "add", "local.carried")
	control("config", "set", "reader.implicit-tls", "127.0.0.1:0")
	control("config", "set", "reader.posts-per-hour", "2")
	control("config", "set", "reader.enabled", "true")
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-reader\n"), 0600); err != nil {
		t.Fatal(err)
	}
	control("reader", "add", "reader-fixture", "--groups", "local.carried", "--password-file", secret)

	address := transitTestAddress(t, control("stats"), "reader implicit TLS")
	first, firstRead := connectReaderFixture(t, site, address, false)
	defer first.Close()
	readerFixtureAuth(t, first, firstRead, "reader-fixture", "fixture-reader", 281)
	second, secondRead := connectReaderFixture(t, site, address, false)
	defer second.Close()
	readerFixtureAuth(t, second, secondRead, "reader-fixture", "fixture-reader", 281)

	posts := 0
	text := func() string {
		posts++
		return readerPostText(fmt.Sprintf("<limit-%d@submit.example.net>", posts), "", "counted")
	}
	onFirst := func(code string) string {
		t.Helper()
		return awaitReply(t, startPost(t, first, firstRead, text()), code)
	}
	onSecond := func(code string) string {
		t.Helper()
		return awaitReply(t, startPost(t, second, secondRead, text()), code)
	}
	onFirst("240")
	onSecond("240")
	if reply := onFirst("441"); !strings.Contains(reply, "posts per hour are limited to 2; the next is possible at ") {
		t.Errorf("refusal %q does not name the limit and the next post", reply)
	}

	control("reader", "limit", "reader-fixture", "--posts", "3")
	if list := control("reader", "list"); list != "reader-fixture\tenabled\tlocal.carried\tposts-per-hour=3\n" {
		t.Errorf("reader list = %q", list)
	}
	onSecond("240")
	onFirst("441")

	// Back at the site's limit, which a reload raises.
	control("reader", "limit", "reader-fixture", "--reset")
	onSecond("441")
	file := filepath.Join(site, "site.yaml")
	config, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(string(config), "\n  posts-per-hour: 2\n", "\n  posts-per-hour: 4\n", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	control("reload")
	onFirst("240")
	onSecond("441")
	if got := statsLine(t, control("stats"), "reader posts over limit"); got != "4" {
		t.Errorf("reader posts over limit = %s; want 4", got)
	}
}
