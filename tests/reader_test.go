package tests

import (
	"bufio"
	"crypto/tls"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	readercore "github.com/isotopp/gonn/internal/reader"

	"github.com/isotopp/gonn/internal/site"
)

func TestReaderServiceCredentialsAndLifecycle(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	siteDir := shortControlTestDir(t)
	initControlTestSite(t, binary, siteDir)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, siteDir))
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, siteDir)
	controlTestCommand(t, binary, siteDir, true, "group", "add", "local.carried")

	secret := filepath.Join(t.TempDir(), "reader-password")
	if err := os.WriteFile(secret, []byte("fixture-reader\n"), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, siteDir, true, "peer", "user", "add", "upstream", "management-fixture", "--password-file", secret)
	controlTestCommand(t, binary, siteDir, true, "reader", "add", "reader-fixture", "--groups", "local.*,!local.hidden", "--password-file", secret)
	controlTestCommand(t, binary, siteDir, true, "reader", "add", "disabled-fixture", "--password-file", secret)
	controlTestCommand(t, binary, siteDir, true, "reader", "disable", "disabled-fixture")

	status := controlTestCommand(t, binary, siteDir, true, "stats")
	implicit := transitTestAddress(t, status, "NNTP implicit TLS")
	startTLS := transitTestAddress(t, status, "NNTP STARTTLS")
	expectNoReaderMode(t, siteDir, implicit)
	upstream, upstreamReader := dialIHAVEPeer(t, binary, siteDir)
	defer upstream.Close()
	before := "<transit-reader-off@example.net>"
	offerArticle(t, upstream, upstreamReader, before, ihaveArticle(before, "local.carried", time.Now(), "", "fixture\r\n"), 235)

	set := func(key, value string) {
		controlTestCommand(t, binary, siteDir, true, "config", "set", key, value)
	}
	set("reader.enabled", "true")
	controlTestCommand(t, binary, siteDir, true, "reload")

	readerConn, reader := connectReaderFixture(t, siteDir, implicit, false)
	defer readerConn.Close()
	readerFixtureAuth(t, readerConn, reader, "reader-fixture", "fixture-reader", 281)
	originalAccounts, err := readercore.ReadAccounts(filepath.Join(siteDir, "nnrp"))
	if err != nil {
		t.Fatal(err)
	}
	accountID := originalAccounts["reader-fixture"].AccountID
	if accountID == "" {
		t.Fatal("reader has no persisted account ID")
	}
	originalConfig, err := site.Read(siteDir)
	if err != nil || originalConfig.Articles.OwnerWithdrawalWindow != 30*24*time.Hour {
		t.Fatalf("unexpected default ownership window: %v, %v", originalConfig.Articles.OwnerWithdrawalWindow, err)
	}
	set("articles.owner-withdrawal-window", "2h")
	controlTestCommand(t, binary, siteDir, false, "config", "set", "articles.owner-withdrawal-window", "0s")
	const owned = "<original-reader-ownership@example.net>"
	sendNNTPCommand(t, readerConn, reader, "POST", 340)
	sendIHAVEBody(t, readerConn, reader, "Message-ID: "+owned+"\r\nFrom: Reader <reader@example.net>\r\n"+
		"Newsgroups: local.carried\r\nSubject: Ownership lifecycle\r\n\r\npost before password rotation\r\n", 240)
	set("articles.owner-withdrawal-window", "1h")

	// A management login is not a reader login. The other refused logins
	// and the reader's commands are tested in internal/nntp.
	refused, refusedReader := connectReaderFixture(t, siteDir, implicit, false)
	readerFixtureAuth(t, refused, refusedReader, "management-fixture", "fixture-reader", 481)
	refused.Close()
	// A listener moved onto the other one's address is refused, and the
	// failed update keeps the listeners as they were.
	controlTestCommand(t, binary, siteDir, false, "config", "set", "nntp.starttls", implicit)
	if updated := controlTestCommand(t, binary, siteDir, true, "stats"); statsListeners(updated) != statsListeners(status) {
		t.Fatalf("failed rebind changed listeners: %q", updated)
	}
	upgrade, upgradeReader := connectReaderFixture(t, siteDir, startTLS, true)
	defer upgrade.Close()
	readerFixtureAuth(t, upgrade, upgradeReader, "reader-fixture", "fixture-reader", 281)
	controlTestCommand(t, binary, siteDir, true, "reader", "disable", "reader-fixture")
	sendNNTPCommand(t, readerConn, reader, "GROUP local.carried", 480)
	controlTestCommand(t, binary, siteDir, true, "reader", "enable", "reader-fixture")

	set("reader.enabled", "false")
	expectClosed(t, upgradeReader, "reader connection after reader mode was turned off")
	expectNoReaderMode(t, siteDir, implicit)
	after := "<transit-reader-disabled@example.net>"
	offerArticle(t, upstream, upstreamReader, after, ihaveArticle(after, "local.carried", time.Now(), "", "fixture\r\n"), 235)

	controlTestCommand(t, binary, siteDir, false, "reader", "groups", "reader-fixture", "local*")
	controlTestCommand(t, binary, siteDir, true, "reader", "groups", "reader-fixture", "comp.*,!comp.test")
	if err := os.WriteFile(secret, []byte("fixture-rotated\n"), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, siteDir, true, "reader", "rotate", "reader-fixture", "--password-file", secret)
	set("reader.enabled", "true")
	stop()
	stop = sync.OnceFunc(startControlTestDaemon(t, binary, siteDir))
	t.Cleanup(stop)
	users := controlTestCommand(t, binary, siteDir, true, "reader", "list")
	if users != "disabled-fixture\tdisabled\t\nreader-fixture\tenabled\tcomp.*,!comp.test\n" {
		t.Fatalf("unexpected saved accounts: %q", users)
	}
	info, err := os.Stat(filepath.Join(siteDir, "nnrp", readercore.AccountsFile))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("reader account file has permissions %o", info.Mode().Perm())
	}
	accounts, err := readercore.ReadAccounts(filepath.Join(siteDir, "nnrp"))
	if err != nil {
		t.Fatal(err)
	}
	if accounts["reader-fixture"].AccountID != accountID {
		t.Fatal("password rotation or restart changed persisted account identity")
	}
	ownership := openArticles(t, siteDir)
	reference := ownership.reference(t, owned)
	arrived := ownership.arrival(t, reference.HistoryID)
	deadline := arrived.Add(2 * time.Hour)
	if _, found, err := ownership.OwnedPostKey(t.Context(), owned, accountID, deadline.Add(-time.Nanosecond)); err != nil || !found {
		t.Fatalf("ownership lost after rotation and restart or changed retention: %v, %v", found, err)
	}
	if _, found, err := ownership.OwnedPostKey(t.Context(), owned, accountID, deadline); err != nil || found {
		t.Fatalf("ownership remained available at deadline: %v, %v", found, err)
	}
	policy := accounts["reader-fixture"].Policy()
	if !policy.Match("comp.misc") || policy.Match("comp.test") || policy.Match("local.carried") {
		t.Fatal("saved reader group policy did not match allowed and excluded groups")
	}
	restarted := controlTestCommand(t, binary, siteDir, true, "stats")
	conn, buf := connectReaderFixture(t, siteDir, transitTestAddress(t, restarted, "NNTP implicit TLS"), false)
	defer conn.Close()
	readerFixtureAuth(t, conn, buf, "reader-fixture", "fixture-reader", 481)
	readerFixtureAuth(t, conn, buf, "reader-fixture", "fixture-rotated", 281)

	accountsPath := filepath.Join(siteDir, "nnrp", readercore.AccountsFile)
	valid, err := os.ReadFile(accountsPath)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, accountsPath, "users: invalid-fixture-secret\n")
	for _, args := range [][]string{{"reload"}, {"reader", "remove", "reader-fixture"}} {
		if output := controlTestCommand(t, binary, siteDir, false, args...); strings.Contains(output, "invalid-fixture-secret") {
			t.Fatalf("%q exposed an invalid account-file scalar: %q", args, output)
		}
	}
	if active := controlTestCommand(t, binary, siteDir, true, "reader", "list"); active != users {
		t.Fatalf("failed reload changed reader accounts: %q", active)
	}
	writeFile(t, accountsPath, string(valid))
	controlTestCommand(t, binary, siteDir, true, "reader", "remove", "reader-fixture")
	sendNNTPCommand(t, conn, buf, "GROUP comp.misc", 480)
	controlTestCommand(t, binary, siteDir, true, "reader", "add", "reader-fixture", "--groups", "local.*", "--password-file", secret)
	recreated, err := readercore.ReadAccounts(filepath.Join(siteDir, "nnrp"))
	if err != nil {
		t.Fatal(err)
	}
	newID := recreated["reader-fixture"].AccountID
	if newID == "" || newID == accountID {
		t.Fatal("recreated login reused its old account identity")
	}
	// The daemon holds the article store open, so the store is changed while
	// the daemon is stopped.
	conn.Close()
	stop()
	ownership = openArticles(t, siteDir)
	if _, found, err := ownership.OwnedPostKey(t.Context(), owned, newID, arrived); err != nil || found {
		t.Fatalf("recreated login inherited earlier post ownership: %v, %v", found, err)
	}

	if count, err := ownership.ClearBodyReferences(t.Context(), []articles.BufferReference{reference}); err != nil || count != 1 {
		t.Fatalf("clear body while retaining ownership: %d, %v", count, err)
	}
	// The week of the arrival has passed, with the day that an article can be
	// dated ahead.
	if weeks, err := ownership.PruneHistory(t.Context(), arrived.AddDate(0, 0, 8)); err != nil || weeks != 1 {
		t.Fatalf("prune history = %d weeks, %v", weeks, err)
	}
	if known, err := ownership.Known(t.Context(), owned); err != nil || known {
		t.Fatalf("ordinary history remains before retry: %v, %v", known, err)
	}
	if err := ownership.Close(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(startControlTestDaemon(t, binary, siteDir))
	restarted = controlTestCommand(t, binary, siteDir, true, "stats")

	transitConn, transitReader := dialIHAVEPeer(t, binary, siteDir)
	defer transitConn.Close()
	sendNNTPCommand(t, transitConn, transitReader, "CHECK "+owned, 438)
	sendNNTPCommand(t, transitConn, transitReader, "IHAVE "+owned, 435)

	replacementConn, replacementReader := connectReaderFixture(t, siteDir, transitTestAddress(t, restarted, "NNTP implicit TLS"), false)
	defer replacementConn.Close()
	readerFixtureAuth(t, replacementConn, replacementReader, "reader-fixture", "fixture-rotated", 281)
	browseResponse(t, replacementConn, replacementReader, "POST", "340")
	sendIHAVEBody(t, replacementConn, replacementReader, "Message-ID: "+owned+"\r\nFrom: Reader <reader@example.net>\r\n"+
		"Newsgroups: local.carried\r\nSubject: Reused Message-ID\r\n\r\nno new publication\r\n", 441)
	if known, err := openArticles(t, siteDir).Known(t.Context(), owned); err != nil || known {
		t.Fatalf("a reused ID was published while ownership remained: %v, %v", known, err)
	}

}

// connectReaderFixture connects a newsreader to the NNTP listener at
// address, with implicit TLS or, with upgrade, by STARTTLS, and switches
// the session to reader mode with MODE READER, before STARTTLS as RFC 4642
// asks. The session has not logged in.
// expectNoReaderMode connects to the implicit TLS listener at address and
// checks that MODE READER is refused while reader.enabled is off, and the
// connection closed.
func expectNoReaderMode(t *testing.T, site, address string) {
	t.Helper()
	conn, reader, greeting := nntpGreeting(t, site, address, true)
	if greeting != "201 gonn ready\r\n" {
		t.Fatalf("greeting %q; want 201 gonn ready", greeting)
	}
	sendNNTPCommand(t, conn, reader, "MODE READER", 502)
	expectClosed(t, reader, "connection after MODE READER got 502")
}

// expectClosed checks that gonn closes the connection of reader, rather
// than leaving it open until the read times out.
func expectClosed(t *testing.T, reader *bufio.Reader, what string) {
	t.Helper()
	if line, err := reader.ReadString('\n'); err == nil {
		t.Fatalf("%s stayed open and sent %q", what, line)
	} else if failure, ok := err.(net.Error); ok && failure.Timeout() {
		t.Fatalf("%s was not closed", what)
	}
}

func connectReaderFixture(t *testing.T, site, address string, upgrade bool) (net.Conn, *bufio.Reader) {
	t.Helper()
	raw := dialTransitTest(t, address)
	if upgrade {
		reader := bufio.NewReader(raw)
		expectNNTPResponse(t, reader, 201)
		sendNNTPCommand(t, raw, reader, "MODE READER", 201)
		sendNNTPCommand(t, raw, reader, "AUTHINFO USER reader-fixture", 483)
		sendNNTPCommand(t, raw, reader, "STARTTLS", 382)
	}
	conn := tls.Client(raw, transitTestCertificate(t, site))
	if err := conn.Handshake(); err != nil {
		raw.Close()
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	if !upgrade {
		expectNNTPResponse(t, reader, 201)
		sendNNTPCommand(t, conn, reader, "MODE READER", 201)
	}
	return conn, reader
}

func readerFixtureAuth(t *testing.T, conn net.Conn, reader *bufio.Reader, name, secret string, want int) {
	t.Helper()
	sendNNTPCommand(t, conn, reader, "AUTHINFO USER "+name, 381)
	sendNNTPCommand(t, conn, reader, "AUTHINFO PASS "+secret, want)
}
