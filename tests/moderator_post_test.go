package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An account gets a moderated group, posts to it, and loses it again in one
// session without a restart, and the peer gets the article with the
// moderator's Approved unchanged (US-02).
func TestModeratorPostsApprovedArticles(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	peer := newDownstreamFixture(t, false, nil)
	defer startControlTestDaemon(t, binary, site)()
	control := func(args ...string) string { return controlTestCommand(t, binary, site, true, args...) }
	control("config", "set", "path-identity", "submit.example.net")
	control("group", "add", "local.review", "--moderated")
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-reader\n"), 0600); err != nil {
		t.Fatal(err)
	}
	control("reader", "add", "mod", "--groups", "local.*", "--moderates", "local.other", "--password-file", secret)
	if list := control("reader", "list"); list != "mod\tenabled\tlocal.*\tmoderates=local.other\n" {
		t.Fatalf("reader list = %q", list)
	}
	control("config", "set", "reader.implicit-tls", "127.0.0.1:0")
	control("config", "set", "reader.enabled", "true")
	setDownstream(t, binary, site, peer.address, "--tls-ca", peer.ca)
	subscribeDownstream(t, binary, site)
	conn, read := connectReaderFixture(t, site, transitTestAddress(t, control("stats"), "reader implicit TLS"), false)
	defer conn.Close()
	readerFixtureAuth(t, conn, read, "mod", "fixture-reader", 281)

	const approved = "aPProved: \"The; Moderator\" <mod@example.net>,\r\n\tSecond <second@example.net>\r\n"
	post := func(id string, want int) {
		t.Helper()
		browseResponse(t, conn, read, "POST", "340")
		sendIHAVEBody(t, conn, read, "From: author@example.org\r\nSubject: Submission\r\nMessage-ID: "+id+
			"\r\nNewsgroups: local.review\r\n"+approved+"\r\nText\r\n", want)
	}
	const id = "<submission@example.org>"
	post(id, 441)
	control("reader", "moderates", "mod", "local.review")
	post(id, 240)
	if got := peer.receive(t); got.kind != "article" || got.id != id || !strings.Contains(string(got.raw), "\r\n"+approved) {
		t.Fatalf("peer got %+v, want the article with %q", got, approved)
	}
	control("reader", "moderates", "mod", "")
	post("<after-revoke@example.org>", 441)
}
