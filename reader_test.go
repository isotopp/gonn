package main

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

	"gonn/internal/metadata"
)

func TestReaderServiceCredentialsAndLifecycle(t *testing.T) {
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.carried")

	secret := filepath.Join(t.TempDir(), "reader-password")
	if err := os.WriteFile(secret, []byte("fixture-reader\n"), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, true, "peer", "user", "add", "upstream", "management-fixture", "--password-file", secret)
	controlTestCommand(t, binary, site, true, "user", "add", "reader-fixture", "--groups", "local.*,!local.hidden", "--password-file", secret)
	controlTestCommand(t, binary, site, true, "user", "add", "disabled-fixture", "--password-file", secret)
	controlTestCommand(t, binary, site, true, "user", "disable", "disabled-fixture")

	status := controlTestCommand(t, binary, site, true, "stats")
	if !strings.Contains(status, "reader implicit TLS: \n") || !strings.Contains(status, "reader STARTTLS: \n") {
		t.Fatalf("reader listeners should be disabled by default: %q", status)
	}
	upstream, upstreamReader := dialIHAVEPeer(t, binary, site)
	defer upstream.Close()
	before := "<transit-reader-off@example.net>"
	offerArticle(t, upstream, upstreamReader, before, ihaveArticle(before, "local.carried", time.Now(), "", "fixture\r\n"), 235)

	set := func(key, value string) {
		controlTestCommand(t, binary, site, true, "operator", "config", "set", key, value)
	}
	set("reader.implicit-tls", "127.0.0.1:0")
	set("reader.starttls", "127.0.0.1:0")
	set("reader.enabled", "true")
	controlTestCommand(t, binary, site, true, "reload")
	status = controlTestCommand(t, binary, site, true, "stats")
	implicit := transitTestAddress(t, status, "reader implicit TLS")
	startTLS := transitTestAddress(t, status, "reader STARTTLS")

	readerConn, reader := connectReaderFixture(t, site, implicit, false)
	defer readerConn.Close()
	sendNNTPCommand(t, readerConn, reader, "GROUP local.carried", 480)
	readerFixtureAuth(t, readerConn, reader, "reader-fixture", "fixture-reader", 281)
	originalAccounts, err := readReaderAccounts(site)
	if err != nil {
		t.Fatal(err)
	}
	accountID := originalAccounts["reader-fixture"].AccountID
	if accountID == "" {
		t.Fatal("reader has no persisted account ID")
	}
	originalConfig, err := readSite(site)
	if err != nil || originalConfig.Articles.OwnerWithdrawalWindow != 30*24*time.Hour {
		t.Fatalf("unexpected default ownership window: %v, %v", originalConfig.Articles.OwnerWithdrawalWindow, err)
	}
	set("articles.owner-withdrawal-window", "2h")
	controlTestCommand(t, binary, site, false, "operator", "config", "set", "articles.owner-withdrawal-window", "0s")
	const owned = "<original-reader-ownership@example.net>"
	sendNNTPCommand(t, readerConn, reader, "POST", 340)
	sendIHAVEBody(t, readerConn, reader, "Message-ID: "+owned+"\r\nFrom: Reader <reader@example.net>\r\n"+
		"Newsgroups: local.carried\r\nSubject: Ownership lifecycle\r\n\r\npost before password rotation\r\n", 240)
	set("articles.owner-withdrawal-window", "1h")

	sendNNTPCommand(t, readerConn, reader, "IHAVE <reader-not-feed@example.net>", 500)
	if caps := getTransitCapabilities(t, readerConn, reader); strings.Contains(caps, "IHAVE") || strings.Contains(caps, "STREAMING") {
		t.Fatalf("reader advertised transit access: %q", caps)
	}
	for _, account := range []struct{ name, secret string }{
		{"disabled-fixture", "fixture-reader"}, {"feed-login", "fixture-secret"}, {"management-fixture", "fixture-reader"},
	} {
		conn, reader := connectReaderFixture(t, site, implicit, false)
		readerFixtureAuth(t, conn, reader, account.name, account.secret, 481)
		conn.Close()
	}
	// Prebind a conflicting reader listener and verify that the failed update
	// keeps the previous reader sockets and the transit service.
	transit := transitTestAddress(t, status, "transit implicit TLS")
	controlTestCommand(t, binary, site, false, "operator", "config", "set", "reader.implicit-tls", transit)
	if updated := controlTestCommand(t, binary, site, true, "stats"); statsListeners(updated) != statsListeners(status) {
		t.Fatalf("failed reader rebind changed listeners: %q", updated)
	}
	upgrade, upgradeReader := connectReaderFixture(t, site, startTLS, true)
	defer upgrade.Close()
	readerFixtureAuth(t, upgrade, upgradeReader, "reader-fixture", "fixture-reader", 281)
	controlTestCommand(t, binary, site, true, "user", "disable", "reader-fixture")
	sendNNTPCommand(t, readerConn, reader, "GROUP local.carried", 480)
	controlTestCommand(t, binary, site, true, "user", "enable", "reader-fixture")

	set("reader.enabled", "false")
	if _, err := upgradeReader.ReadByte(); err == nil {
		t.Fatal("reader connection stayed usable after the service was disabled")
	} else if failure, ok := err.(net.Error); ok && failure.Timeout() {
		t.Fatal("reader connection was not closed after the service was disabled")
	}
	if conn, err := net.DialTimeout("tcp", implicit, time.Second); err == nil {
		conn.Close()
		t.Fatal("reader listener stayed open after disable")
	}
	after := "<transit-reader-disabled@example.net>"
	offerArticle(t, upstream, upstreamReader, after, ihaveArticle(after, "local.carried", time.Now(), "", "fixture\r\n"), 235)

	controlTestCommand(t, binary, site, false, "user", "groups", "reader-fixture", "local*")
	controlTestCommand(t, binary, site, true, "user", "groups", "reader-fixture", "comp.*,!comp.test")
	if err := os.WriteFile(secret, []byte("fixture-rotated\n"), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, true, "user", "rotate", "reader-fixture", "--password-file", secret)
	set("reader.enabled", "true")
	stop()
	defer startControlTestDaemon(t, binary, site)()
	users := controlTestCommand(t, binary, site, true, "user", "list")
	if users != "disabled-fixture\tdisabled\t\nreader-fixture\tenabled\tcomp.*,!comp.test\n" {
		t.Fatalf("unexpected saved accounts: %q", users)
	}
	info, err := os.Stat(filepath.Join(site, readerAccountsFile))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("reader account file has permissions %o", info.Mode().Perm())
	}
	accounts, err := readReaderAccounts(site)
	if err != nil {
		t.Fatal(err)
	}
	if accounts["reader-fixture"].AccountID != accountID {
		t.Fatal("password rotation or restart changed persisted account identity")
	}
	ownership, err := metadata.Open(t.Context(), filepath.Join(site, "storage", metadataFilename))
	if err != nil {
		t.Fatal(err)
	}
	defer ownership.Close()
	entry, err := ownership.Lookup(t.Context(), owned)
	if err != nil {
		t.Fatal(err)
	}
	deadline := entry.ArrivedAt.Add(2 * time.Hour)
	if _, found, err := ownership.OwnedPostKey(t.Context(), owned, accountID, deadline.Add(-time.Nanosecond)); err != nil || !found {
		t.Fatalf("ownership lost after rotation and restart or changed retention: %v, %v", found, err)
	}
	if _, found, err := ownership.OwnedPostKey(t.Context(), owned, accountID, deadline); err != nil || found {
		t.Fatalf("ownership remained available at deadline: %v, %v", found, err)
	}
	policy := accounts["reader-fixture"].policy
	if !policy.Match("comp.misc") || policy.Match("comp.test") || policy.Match("local.carried") {
		t.Fatal("saved reader group policy did not match allowed and excluded groups")
	}
	restarted := controlTestCommand(t, binary, site, true, "stats")
	conn, buf := connectReaderFixture(t, site, transitTestAddress(t, restarted, "reader implicit TLS"), false)
	defer conn.Close()
	readerFixtureAuth(t, conn, buf, "reader-fixture", "fixture-reader", 481)
	readerFixtureAuth(t, conn, buf, "reader-fixture", "fixture-rotated", 281)

	if err := os.WriteFile(filepath.Join(site, readerAccountsFile), []byte("users: invalid-fixture-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if output := controlTestCommand(t, binary, site, false, "reload"); strings.Contains(output, "invalid-fixture-secret") {
		t.Fatalf("reload exposed an invalid account-file scalar: %q", output)
	}
	if active := controlTestCommand(t, binary, site, true, "user", "list"); active != users {
		t.Fatalf("failed reload changed reader accounts: %q", active)
	}
	controlTestCommand(t, binary, site, true, "user", "remove", "reader-fixture")
	sendNNTPCommand(t, conn, buf, "GROUP comp.misc", 480)
	controlTestCommand(t, binary, site, true, "user", "add", "reader-fixture", "--groups", "local.*", "--password-file", secret)
	recreated, err := readReaderAccounts(site)
	if err != nil {
		t.Fatal(err)
	}
	newID := recreated["reader-fixture"].AccountID
	if newID == "" || newID == accountID {
		t.Fatal("recreated login reused its old account identity")
	}
	if _, found, err := ownership.OwnedPostKey(t.Context(), owned, newID, entry.ArrivedAt); err != nil || found {
		t.Fatalf("recreated login inherited earlier post ownership: %v, %v", found, err)
	}

	var refs []metadata.BufferReference
	if err := ownership.VisitBufferReferences(t.Context(), entry.Body.Token.BufferID, func(ref metadata.BufferReference) error {
		if ref.MessageID == owned {
			refs = append(refs, ref)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if count, err := ownership.ClearBodyReferences(t.Context(), refs); err != nil || count != 1 {
		t.Fatalf("clear body while retaining ownership: %d, %v", count, err)
	}
	if _, err := ownership.PruneAbsentHistory(t.Context(), entry.ArrivedAt.Add(time.Nanosecond), 10); err != nil {
		t.Fatal(err)
	}
	if known, err := ownership.Known(t.Context(), owned); err != nil || known {
		t.Fatalf("ordinary history remains before retry: %v, %v", known, err)
	}

	transitConn, transitReader := dialIHAVEPeer(t, binary, site)
	defer transitConn.Close()
	sendNNTPCommand(t, transitConn, transitReader, "CHECK "+owned, 438)
	sendNNTPCommand(t, transitConn, transitReader, "IHAVE "+owned, 435)

	replacementConn, replacementReader := connectReaderFixture(t, site, transitTestAddress(t, restarted, "reader implicit TLS"), false)
	defer replacementConn.Close()
	readerFixtureAuth(t, replacementConn, replacementReader, "reader-fixture", "fixture-rotated", 281)
	browseResponse(t, replacementConn, replacementReader, "POST", "340")
	sendIHAVEBody(t, replacementConn, replacementReader, "Message-ID: "+owned+"\r\nFrom: Reader <reader@example.net>\r\n"+
		"Newsgroups: local.carried\r\nSubject: Reused Message-ID\r\n\r\nno new publication\r\n", 441)
	if known, err := ownership.Known(t.Context(), owned); err != nil || known {
		t.Fatalf("a reused ID was published while ownership remained: %v, %v", known, err)
	}

}

func connectReaderFixture(t *testing.T, site, address string, upgrade bool) (net.Conn, *bufio.Reader) {
	t.Helper()
	raw := dialTransitTest(t, address)
	if upgrade {
		reader := bufio.NewReader(raw)
		expectNNTPResponse(t, reader, 201)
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
	}
	return conn, reader
}

func readerFixtureAuth(t *testing.T, conn net.Conn, reader *bufio.Reader, name, secret string, want int) {
	t.Helper()
	sendNNTPCommand(t, conn, reader, "AUTHINFO USER "+name, 381)
	sendNNTPCommand(t, conn, reader, "AUTHINFO PASS "+secret, want)
}
