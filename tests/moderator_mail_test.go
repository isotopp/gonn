package tests

import (
	"bytes"
	"encoding/base64"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"gonn/internal/nntp"
	"gonn/internal/submission/submissiontest"
)

// The whole way of a post to a moderated group (US-04 of the
// moderated-groups epic, RFC 5537 §3.5 step 7 and §3.5.1): a reader posts,
// the mail server gets the post wrapped, a moderator's account posts it
// approved under the same Message-ID, and the reader and a peer get it.
// config set and reload both reach the next post.
func TestAPostGoesToTheModeratorAndComesBackApproved(t *testing.T) {
	t.Parallel()
	server := submissiontest.Start(t, submissiontest.Options{})
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	peer := newDownstreamFixture(t, false, nil)
	password := filepath.Join(site, "mail.password")
	writeFile(t, password, submissiontest.Password+"\n")
	chmod(t, password, 0600)
	writeFile(t, filepath.Join(site, "mail-ca.pem"), string(submissiontest.CA()))
	writeFile(t, filepath.Join(site, "nnrp", "moderators"), "local.*:%s@moderators.example\n")

	var log bytes.Buffer
	process, stopped := startLoggedControlTestProcess(t, binary, site, &log)
	stop := func() {
		_ = process.Signal(syscall.SIGTERM)
		select {
		case err := <-stopped:
			if err != nil {
				t.Errorf("stop gonn: %v", err)
			}
		case <-time.After(daemonGuard()):
			_ = process.Kill()
			<-stopped
			t.Error("daemon did not stop")
		}
	}
	defer func() { stop() }()
	control := func(args ...string) string { return controlTestCommand(t, binary, site, true, args...) }
	for _, setting := range [][2]string{
		{"path-identity", "submit.example.net"}, {"reader.implicit-tls", "127.0.0.1:0"}, {"reader.enabled", "true"},
		{"mail.username", submissiontest.Username}, {"mail.password-file", "mail.password"},
		{"mail.from", "news@site.example"}, {"mail.ca-file", "mail-ca.pem"}, {"mail.server", server.Address},
	} {
		control("config", "set", setting[0], setting[1])
	}
	control("group", "add", "local.review", "--moderated")
	secret := filepath.Join(t.TempDir(), "password")
	writeFile(t, secret, "fixture-reader\n")
	control("reader", "add", "poster", "--groups", "local.*", "--password-file", secret)
	control("reader", "add", "mod", "--groups", "local.*", "--moderates", "local.review", "--password-file", secret)
	setDownstream(t, binary, site, peer.address, "--tls-ca", peer.ca)
	subscribeDownstream(t, binary, site)

	address := transitTestAddress(t, control("stats"), "reader implicit TLS")
	poster, posterRead := connectReaderFixture(t, site, address, false)
	defer poster.Close()
	readerFixtureAuth(t, poster, posterRead, "poster", "fixture-reader", 281)
	mod, modRead := connectReaderFixture(t, site, address, false)
	defer mod.Close()
	readerFixtureAuth(t, mod, modRead, "mod", "fixture-reader", 281)

	// The status of the group for newsreaders (US-05).
	checkBrowseLines(t, poster, posterRead, "LIST ACTIVE local.review", "215", "local.review 0 1 m")

	const id = "<submission@example.org>"
	post := func(id string) string {
		return "From: author@example.org\r\nSubject: Submission\r\nMessage-ID: " + id + "\r\nNewsgroups: local.review\r\nDate: " +
			time.Now().UTC().Format(time.RFC1123Z) + "\r\nX-Latin: \xfc\r\n\r\n.dot\r\ntrailing \r\n\xff\r\n"
	}
	first := post(id)
	if reply := awaitReply(t, startPost(t, poster, posterRead, first), "240"); reply != "240 Article sent to the moderator for approval "+id+"\r\n" {
		t.Errorf("reply %q", reply)
	}
	browseResponse(t, poster, posterRead, "STAT "+id, "430")
	messages := server.Messages()
	if len(messages) != 1 || messages[0].From != "news@site.example" || messages[0].To != "local-review@moderators.example" {
		t.Fatalf("mailed %q", messages)
	}
	if bytes.Contains(messages[0].Text, []byte("127.0.0.1")) {
		t.Errorf("the mail names the poster's address:\n%s", messages[0].Text)
	}
	message, err := mail.ReadMessage(bytes.NewReader(messages[0].Text))
	if err != nil {
		t.Fatal(err)
	}
	var unwrapped bytes.Buffer
	if _, err := unwrapped.ReadFrom(base64.NewDecoder(base64.StdEncoding, message.Body)); err != nil {
		t.Fatal(err)
	}
	if unwrapped.String() != first || message.Header.Get("Content-Type") != "application/news-transmission; usage=moderate" {
		t.Fatalf("mailed as %q:\n%q\nwant\n%q", message.Header.Get("Content-Type"), unwrapped.String(), first)
	}

	awaitReply(t, startPost(t, mod, modRead, "Approved: mod@example.net\r\n"+unwrapped.String()), "240")
	browseResponse(t, poster, posterRead, "STAT "+id, "223")
	if got := peer.receive(t); got.kind != "article" || got.id != id || !strings.Contains(string(got.raw), "\r\nX-Latin: \xfc\r\n") {
		t.Errorf("the peer got %+v", got)
	}

	file := filepath.Join(site, "site.yaml")
	config, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, file, strings.Replace(string(config), "news@site.example", "reloaded@site.example", 1))
	control("reload")
	awaitReply(t, startPost(t, poster, posterRead, post("<after-reload@example.org>")), "240")
	if messages := server.Messages(); len(messages) != 2 || messages[1].From != "reloaded@site.example" {
		t.Errorf("after reload mailed %q", messages)
	}
	control("config", "set", "mail.server", "")
	checkBrowseLines(t, poster, posterRead, "LIST COUNTS local.review", "215", "local.review 1 1 1 n")
	awaitReply(t, startPost(t, poster, posterRead, post("<mail-off@example.org>")), "441")
	stats := control("stats")
	if sent, failed := statsLine(t, stats, "reader posts forwarded"), statsLine(t, stats, "reader posts forward failed prepare"); sent != "2" || failed != "1" {
		t.Errorf("forwarded %s, failed %s; want 2 and 1", sent, failed)
	}

	accounts, err := nntp.ReadReaderAccounts(filepath.Join(site, "nnrp"))
	if err != nil {
		t.Fatal(err)
	}
	stop()
	stop = func() {}
	who := " account=" + accounts["poster"].AccountID + " group=local.review message-id="
	for _, want := range []string{
		`INFO post sent to the moderator` + who + id,
		`WARN post not sent to the moderator` + who + `<mail-off@example.org> step=prepare error="mail is off"`,
	} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("the log lacks %q:\n%s", want, log.String())
		}
	}
}
