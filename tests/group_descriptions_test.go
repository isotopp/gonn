package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Group descriptions in LIST NEWSGROUPS (RFC 3977 §7.6.6; T-12 of the
// protocol-conformance epic, US-07) on a running daemon: one set by group
// add and one by group describe show for the groups the reader may see,
// with " (Moderated)" for a moderated group, and stay across a restart.
// A description edited in groups.yaml shows after a reload; an invalid
// one fails the reload, which keeps the old ones.
func TestGroupDescriptionsInListNewsgroups(t *testing.T) {
	t.Parallel()
	s := startControlSite(t, nil)
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-reader\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.command("reader", "add", "reader-fixture", "--groups", "local.*,!local.hidden", "--password-file", secret)
	s.command("config", "set", "reader.implicit-tls", "127.0.0.1:0")
	s.command("config", "set", "reader.enabled", "true")

	s.command("group", "add", "local.go", "--description", "The Go language, C# not")
	s.command("group", "add", "local.news", "--moderated")
	s.command("group", "describe", "local.news", "Site\tnews")
	s.command("group", "add", "local.plain")
	s.command("group", "add", "local.hidden", "--description", "Not for readers")
	s.command("group", "add", "local.cleared", "--description", "Going")
	s.command("group", "describe", "local.cleared", "")

	check := func(want ...string) {
		t.Helper()
		conn, read := connectReaderFixture(t, s.site, transitTestAddress(t, s.command("stats"), "reader implicit TLS"), false)
		defer conn.Close()
		readerFixtureAuth(t, conn, read, "reader-fixture", "fixture-reader", 281)
		checkBrowseLines(t, conn, read, "LIST NEWSGROUPS", "215", want...)
	}
	described := []string{"local.go\tThe Go language, C# not", "local.news\tSite\tnews (Moderated)"}
	check(described...)
	wantList := "local.admin\tunmoderated\nlocal.cleared\tunmoderated\nlocal.go\tunmoderated\tThe Go language, C# not\n" +
		"local.hidden\tunmoderated\tNot for readers\nlocal.news\tmoderated (wrapped)\tSite\tnews\nlocal.plain\tunmoderated\n"
	if list := s.groups(); list != wantList {
		t.Errorf("group list = %q, want %q", list, wantList)
	}

	s.stopDaemon()
	s.start()
	check(described...)

	path := filepath.Join(s.site, "groups.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(data), "The Go language, C# not", "Edited by hand", 1)
	if edited == string(data) {
		t.Fatalf("groups.yaml does not hold the description of local.go:\n%s", data)
	}
	if err := os.WriteFile(path, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	s.command("reload")
	check("local.go\tEdited by hand", described[1])

	invalid := strings.Replace(edited, "Edited by hand", "Edited (Moderated)", 1)
	if err := os.WriteFile(path, []byte(invalid), 0o600); err != nil {
		t.Fatal(err)
	}
	if output := controlTestCommand(t, s.binary, s.site, false, "reload"); !strings.Contains(output, `"local.go"`) {
		t.Errorf("reload of an invalid description said %q, want it to name local.go", output)
	}
	check("local.go\tEdited by hand", described[1])
}

// feedControl offers a control message in local.admin with the Control
// header value, the extra header lines and the body given, expecting 235.
func (s *controlSite) feedControl(id, control, headers, body string) {
	s.t.Helper()
	conn, reader := dialIHAVEPeer(s.t, s.binary, s.site)
	defer conn.Close()
	raw := ihaveArticle(id, "local.admin", time.Now(),
		"Approved: admin@example.net\r\nSender: admin@example.net\r\nControl: "+control+"\r\n"+headers, body)
	offerArticle(s.t, conn, reader, id, raw, 235)
	sendNNTPCommand(s.t, conn, reader, "QUIT", 205)
}

// Descriptions from approved newgroups (RFC 5537 §5.2.1; T-13 of the
// protocol-conformance epic, US-07) on a running daemon: one from an
// application/news-groupinfo part of a multipart/mixed body creates a
// moderated group, and one from the legacy line replaces the description
// of a carried group whose moderation stays. group control list shows
// them pending; after approval LIST NEWSGROUPS shows them, also after a
// restart.
func TestApprovedNewgroupDescriptionsInListNewsgroups(t *testing.T) {
	t.Parallel()
	s := startControlSite(t, nil)
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-reader\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.command("reader", "add", "reader-fixture", "--groups", "local.*", "--password-file", secret)
	s.command("config", "set", "reader.implicit-tls", "127.0.0.1:0")
	s.command("config", "set", "reader.enabled", "true")
	s.command("group", "add", "local.go", "--description", "The old text")

	s.feedControl("<ng-info@example.net>", "newgroup local.info moderated",
		"MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=\"nxtprt\"\r\n",
		"This is a MIME control message.\r\n--nxtprt\r\nContent-Type: application/news-groupinfo; charset=us-ascii\r\n\r\n"+
			"For your newsgroups file:\r\nlocal.info\tAbout the local.* groups (Moderated)\r\n\r\n"+
			"--nxtprt\r\nContent-Type: text/plain; charset=us-ascii\r\n\r\nAnnouncements.\r\n--nxtprt--\r\n")
	s.feedControl("<ng-go@example.net>", "newgroup local.go", "",
		"Please update local.go.\r\n\r\nFor your newsgroups file:\r\nlocal.go\tThe Go language\r\n")
	want := "pending: 2 of at most 10000\n<ng-info@example.net>\tnewgroup local.info moderated\tAbout the local.* groups\n" +
		"<ng-go@example.net>\tnewgroup local.go\tThe Go language\n"
	if got := s.pending(); got != want {
		t.Fatalf("pending = %q, want %q", got, want)
	}
	s.command("group", "control", "approve", "<ng-info@example.net>")
	s.command("group", "control", "approve", "<ng-go@example.net>")

	check := func() {
		t.Helper()
		conn, read := connectReaderFixture(t, s.site, transitTestAddress(t, s.command("stats"), "reader implicit TLS"), false)
		defer conn.Close()
		readerFixtureAuth(t, conn, read, "reader-fixture", "fixture-reader", 281)
		checkBrowseLines(t, conn, read, "LIST NEWSGROUPS", "215",
			"local.go\tThe Go language", "local.info\tAbout the local.* groups (Moderated)")
	}
	check()
	s.stopDaemon()
	s.start()
	check()
}
