package tests

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gonn/internal/spool"
)

func TestReaderRetrievalUsesFiledGroupAccessAndCurrentArticle(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	buffer := filepath.Join(site, "storage", "default.cycbuff")
	if err := os.Remove(buffer); err != nil {
		t.Fatal(err)
	}
	if err := spool.Create(buffer, 16<<10); err != nil {
		t.Fatal(err)
	}
	defer startControlTestDaemon(t, binary, site)()
	configureIHAVEPeer(t, binary, site)
	control := func(args ...string) string { return controlTestCommand(t, binary, site, true, args...) }
	control("config", "set", "path-identity", "reader.example.net")
	for _, group := range []string{"local.public", "local.private", "local.second"} {
		control("group", "add", group)
	}

	upstream, feed := dialIHAVEPeer(t, binary, site)
	defer upstream.Close()
	post := func(id, groups, extra, body string) string {
		t.Helper()
		raw := ihaveArticle(id, groups, time.Now(), extra, body)
		offerArticle(t, upstream, feed, id, raw, 235)
		return raw
	}
	const first = "<reader-empty@example.net>"
	const crosspost = "<Reader-Crosspost@example.net>"
	const denied = "<reader-denied@example.net>"
	const withdrawn = "<reader-withdrawn@example.net>"
	const remoteXref = "xReF: upstream.example local.public:900\r\n\tlocal.private:987\r\n"
	post(first, "local.public", "", "")
	post(denied, "local.private,local.unfiled", "", "private\r\n")
	const body = ".leading dot\r\n.\r\n=AE\r\n"
	var longNewsgroups strings.Builder
	for i := range 12 {
		fmt.Fprintf(&longNewsgroups, "unfiled.long.enough.to.pass.the.cache.boundary%d,", i)
	}
	crosspostRaw := post(crosspost, "local.public,local.private,\r\n "+longNewsgroups.String()+"local.unfiled,local.second",
		"Content-Transfer-Encoding: quoted-printable\r\n"+remoteXref+"X-Preserved: one\r\n\ttwo\r\n", body)
	post(withdrawn, "local.public", "", "withdraw me\r\n")
	control("group", "add", "local.unfiled")

	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-reader\n"), 0600); err != nil {
		t.Fatal(err)
	}
	const access = "local.*,!local.private"
	control("reader", "add", "reader-fixture", "--groups", access, "--password-file", secret)
	control("config", "set", "reader.implicit-tls", "127.0.0.1:0")
	control("config", "set", "reader.enabled", "true")
	conn, read := connectReaderFixture(t, site, transitTestAddress(t, control("stats"), "reader implicit TLS"), false)
	defer conn.Close()
	status := func(command, want string) {
		t.Helper()
		browseResponse(t, conn, read, command, want)
	}
	lines := func(command, want string, block ...string) {
		t.Helper()
		checkBrowseLines(t, conn, read, command, want, block...)
	}
	// The reply codes of retrieval and the current-article rules are
	// tested in internal/nntp. This is the end-to-end test of retrieving
	// what came in over transit: the site added to Path, the remote Xref
	// replaced, encoded headers
	// and bodies kept byte for byte, group access by the filed groups, a
	// policy change, a cancel, and spool wrap.
	readerFixtureAuth(t, conn, read, "reader-fixture", "fixture-reader", 281)
	status("STAT "+strings.ToLower(crosspost), "430") // Message-IDs are case-sensitive.
	status("GROUP local.unfiled", "211 0 1 0 local.unfiled")
	status("STAT", "420")
	status("ARTICLE 1", "423")

	head, _, _ := strings.Cut(strings.Replace(relayedArticle(crosspostRaw, "reader.example.net"), remoteXref, "", 1), "\r\n\r\n")
	wantHead := append(strings.Split(head, "\r\n"), "Xref: reader.example.net local.public:2 local.second:1")
	wantBody := []string{"..leading dot", "..", "=AE"}
	wantArticle := append(append(append([]string{}, wantHead...), ""), wantBody...)
	lines("ARTICLE "+crosspost, "220 0 "+crosspost, wantArticle...)
	status("STAT", "420")
	status("ARTICLE "+denied, "430")
	status("GROUP local.public", "211 3 1 3 local.public")
	lines("BODY", "222 1 "+first)
	lines("HEAD "+crosspost, "221 0 "+crosspost, wantHead...)
	status("STAT", "223 1 "+first)
	lines("ARTICLE 2", "220 2 "+crosspost, wantArticle...)
	lines("BODY", "222 2 "+crosspost, wantBody...)
	lines("BODY "+crosspost, "222 0 "+crosspost, wantBody...)
	status("STAT "+crosspost, "223 0 "+crosspost)
	status("STAT", "223 2 "+crosspost)

	control("reader", "groups", "reader-fixture", "local.second")
	restrictedHead := append(strings.Split(head, "\r\n"), "Xref: reader.example.net local.second:1")
	lines("HEAD "+crosspost, "221 0 "+crosspost, restrictedHead...)
	status("STAT", "412")
	status("GROUP local.second", "211 1 1 1 local.second")
	lines("HEAD 1", "221 1 "+crosspost, restrictedHead...)
	control("reader", "groups", "reader-fixture", access)
	status("GROUP local.public", "211 3 1 3 local.public")
	status("STAT 3", "223 3 "+withdrawn)
	post("<reader-cancel@example.net>", "local.public", "Control: cancel "+withdrawn+"\r\n", "cancellation\r\n")
	status("BODY "+withdrawn, "430")
	status("STAT 3", "423")
	status("ARTICLE", "420")

	status("STAT 2", "223 2 "+crosspost)
	post("<reader-spool-wrap@example.net>", "local.private", "", strings.Repeat("w", 3600)+"\r\n")
	status("HEAD "+crosspost, "430")
	status("STAT 2", "423")
	status("BODY", "420")
	lines("LISTGROUP local.public 2", "211", "2") // The stale mapping still exists before maintenance.
}
