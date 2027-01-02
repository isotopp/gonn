package nntp_test

import (
	"bufio"
	"cmp"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articles/articlestest"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/nntp"
	"github.com/isotopp/gonn/internal/password"
	"github.com/isotopp/gonn/internal/peerflow"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/postlimit"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spamhits"
	"github.com/isotopp/gonn/internal/spool"
	"github.com/isotopp/gonn/internal/storage"
)

// The logins of the fixtures. The feed's password has inner spaces, which
// AUTHINFO PASS keeps.
const (
	feedPeer       = "upstream"
	feedUser       = "feed-login"
	feedSecret     = "feed secret with spaces"
	readerUser     = "reader"
	readerSecret   = "reader-secret"
	disabledReader = "disabled"
	pathIdentity   = "news.example"
	// feedIdentity is the feed's Path identity, which feedArticle's Path
	// starts with.
	feedIdentity = "upstream.example"
)

// The carried groups of every test site. The reader sees local.* but not
// local.hidden.
const (
	carriedGroup   = "local.carried"
	hiddenGroup    = "local.hidden"
	emptyGroup     = "local.empty"
	moderatedGroup = "local.moderated"
	readerGroups   = "local.*,!local.hidden"
	// carriedDescription has 8-bit bytes, which LIST NEWSGROUPS passes
	// on unchanged (RFC 3977 §7.6.6). The empty group has none.
	carriedDescription = "Carried\t\xdcber, C# and UTF-8 \xc3\xa4"
)

// fixtures are made once for the test binary: hashing a password and making
// a key cost more than the tests that use them.
var fixtures struct {
	certificate tls.Certificate
	roots       *x509.CertPool
	registry    peers.Registry
	readers     reader.Accounts
}

func TestMain(m *testing.M) {
	os.Exit(func() int {
		dir, err := os.MkdirTemp("", "gonn-nntp-test")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer os.RemoveAll(dir)
		if err := makeFixtures(dir); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return m.Run()
	}())
}

func makeFixtures(dir string) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"}, DNSNames: []string{"localhost"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return err
	}
	fixtures.certificate = tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
	fixtures.roots = x509.NewCertPool()
	fixtures.roots.AddCert(leaf)

	verifier, err := password.Hash(feedSecret)
	if err != nil {
		return err
	}
	if fixtures.registry, err = peers.NewRegistry([]peers.Peer{
		{Name: feedPeer, Inbound: &peers.Inbound{Username: feedUser, Verifier: verifier}, PathIdentities: []string{feedIdentity}},
	}); err != nil {
		return err
	}
	readers := reader.Accounts{}
	for _, change := range []struct {
		action string
		args   []string
	}{
		{"user.add", []string{readerUser, readerGroups, readerSecret}},
		{"user.add", []string{disabledReader, readerGroups, readerSecret}},
		{"user.disable", []string{disabledReader}},
	} {
		if readers, err = readers.Change(dir, change.action, change.args); err != nil {
			return err
		}
	}
	fixtures.readers = readers
	return nil
}

// testSite is the service with its collaborators: its stores and a
// cycbuff in a temporary directory, admission over them, the peer flow,
// and a delivery that records what is queued.
type testSite struct {
	t         *testing.T
	settings  reader.Settings // What the reader core has at first.
	access    *reader.Service // The reader core.
	sessions  *nntp.Access
	flow      *peerflow.Flow
	admission *admission.Service
	history   *articles.Store
	controls  *metadata.Store
	delivery  *recordedDelivery
	service   *nntp.Service
	now       func() time.Time
}

type siteOptions struct {
	// syncNow is the reader core's SyncNow; nil confirms a post at once.
	syncNow func(context.Context) error
	// failures is the login failure counter; nil selects one that never
	// delays or locks out, so failed logins in one test cost nothing more.
	failures *loginguard.Counter
	// now is admission's clock, the one of arrival times; nil selects
	// time.Now.
	now func() time.Time
	// posts counts the posts for the accounts' limits; nil selects the
	// reader core's own. The test sites have no limits unless a test
	// publishes them.
	posts *postlimit.Counter
	// state is the admission state; nil selects one that admits posts.
	state *admissionstate.Tracker
	// maxBytes is the largest article; zero selects maxArticleBytes.
	maxBytes int
	// filing runs while an article is filed, on its ingest worker; nil does nothing.
	filing func()
	// lookupError, if it returns an error, is that of admission's history
	// lookups; nil selects lookups that work.
	lookupError func() error
	// sessionLimit and loginsPerAddress are the service's SessionLimit
	// and LoginSessionsPerAddress; zero selects 128 and 32.
	sessionLimit, loginsPerAddress int
	// junk gives the site the group junk, with a buffer of its own.
	junk bool
	// spamBuffer does the same for the group spam.
	spamBuffer bool
	// spam is the spam filter; nil selects none.
	spam *spamfilter.Filter
	// spamHits gets what the filter finds; nil selects none.
	spamHits *spamhits.List
	// legacyPeer is the service's LegacyPeer; nil selects none.
	legacyPeer func(netip.Addr) (string, bool)
}

// spamFilter is options.spam for admission, which takes an interface.
func (o siteOptions) spamFilter() admission.SpamFilter {
	if o.spam == nil {
		return nil
	}
	return o.spam
}

// ingestLimit is how many articles the test sites file at once.
const ingestLimit = 4

// maxArticleBytes is the article size limit of the test sites.
const maxArticleBytes = 8 << 10

func newTestSite(t *testing.T, options siteOptions) *testSite {
	t.Helper()
	dir := t.TempDir()
	storageDir := filepath.Join(dir, "storage")
	if err := os.Mkdir(storageDir, 0700); err != nil {
		t.Fatal(err)
	}
	controls, err := metadata.Open(context.Background(), filepath.Join(storageDir, metadata.Filename))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controls.Close() })
	history := articlestest.Open(t, storageDir, articles.Options{})
	const mebibyte = 1 << 20
	buffer := 1 // MiB, with room for some of the largest articles.
	if options.maxBytes > 0 {
		buffer += 4 * options.maxBytes / mebibyte
	}
	if err := spool.Create(filepath.Join(storageDir, "default.cycbuff"), int64(buffer)*mebibyte); err != nil {
		t.Fatal(err)
	}
	config := fmt.Sprintf("buffers:\n  - {name: default, size: %dMiB}\n", buffer)
	for name, wanted := range map[string]bool{groups.Junk: options.junk, groups.Spam: options.spamBuffer} {
		if !wanted {
			continue
		}
		if err := spool.Create(filepath.Join(storageDir, name+".cycbuff"), 128<<10); err != nil {
			t.Fatal(err)
		}
		config += "  - {name: " + name + ", size: 128KiB}\n"
	}
	config += "rules:\n  - {name: default, groups: '*', to: default}\n"
	if options.junk || options.spamBuffer || options.maxBytes > 0 {
		if err := os.WriteFile(filepath.Join(dir, "storage.yaml"), []byte(config), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	manager, err := storage.Open(dir, storageDir, spool.Options{}, history)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = manager.Close() })
	catalogue, err := groups.NewCatalogue([]groups.Group{
		{Name: carriedGroup, Description: carriedDescription}, {Name: hiddenGroup, Description: "Hidden"}, {Name: emptyGroup},
		{Name: moderatedGroup, Moderated: true, Description: "Announcements"},
	})
	if err != nil {
		t.Fatal(err)
	}
	limits := site.DefaultArticleSettings()
	limits.MaxBytes = cmp.Or(options.maxBytes, maxArticleBytes)
	limits.Junk = options.junk
	delivery := &recordedDelivery{filing: options.filing}
	var filing admission.ArticleStore = history
	if options.lookupError != nil {
		filing = failingLookups{history, options.lookupError}
	}
	s := &testSite{
		t: t, history: history, controls: controls, delivery: delivery, flow: peerflow.New(fixtures.registry),
		admission: admission.New(admission.Options{
			Site: dir, History: filing, Controls: controls, Storage: manager, Delivery: delivery, Articles: limits, Groups: catalogue,
			Now: options.now, State: options.state, Spam: options.spamFilter(), SpamHits: options.spamHits,
		}),
		settings: reader.Settings{
			Accounts: fixtures.readers, Catalogue: catalogue,
			PathIdentity: pathIdentity, ComplaintsTo: "abuse@example.net", Junk: options.junk,
		},
	}
	s.access = reader.New(reader.Options{
		Admission: s.admission, Articles: history, Storage: manager, SyncNow: options.syncNow, PostCounter: options.posts,
	}, s.settings)
	s.sessions = nntp.NewAccess(nntp.Settings{Registry: fixtures.registry, PathIdentity: pathIdentity})
	s.now = options.now
	if s.now == nil {
		s.now = time.Now
	}
	failures := options.failures
	if failures == nil {
		failures = loginguard.New(loginguard.Options{DelayAfter: 1000}, nil, nil)
	}
	sessionLimit, loginsPerAddress := options.sessionLimit, options.loginsPerAddress
	if sessionLimit == 0 {
		sessionLimit = 128
	}
	if loginsPerAddress == 0 {
		loginsPerAddress = 32
	}
	s.service = nntp.New(context.Background(), nntp.Options{
		Access: s.sessions, Readers: s.access, Admission: s.admission, Flow: s.flow, History: history, Controls: controls, Storage: manager,
		LegacyPeer:   options.legacyPeer,
		Certificate:  func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return &fixtures.certificate, nil },
		SessionLimit: sessionLimit, LoginSessionsPerAddress: loginsPerAddress, IngestLimit: ingestLimit,
		LoginFailures: failures, ReaderMode: true,
	})
	t.Cleanup(s.service.Close)
	return s
}

// withModerates returns the accounts with the patterns of the groups one of
// them moderates replaced.
func withModerates(t *testing.T, accounts reader.Accounts, username, patterns string) reader.Accounts {
	t.Helper()
	next, err := accounts.Change(t.TempDir(), "user.moderates", []string{username, patterns})
	if err != nil {
		t.Fatal(err)
	}
	return next
}

// file files a feed article as a transit session would, dated by the
// clock of the site, which refuses one from its future.
func (s *testSite) file(id, newsgroups, body string) {
	s.t.Helper()
	disposition, err := s.admission.File(context.Background(), admission.Transfer{Peer: feedPeer, Identities: []string{feedIdentity}, PathIdentity: pathIdentity}, id, []byte(feedArticleAt(s.now(), id, newsgroups, body)))
	if disposition != counters.TransferAccepted {
		s.t.Fatalf("file %s: %v, %v", id, disposition, err)
	}
}

// filed reports whether the site's history knows the Message-ID.
func (s *testSite) filed(id string) bool {
	s.t.Helper()
	known, err := s.history.Known(context.Background(), id)
	if err != nil {
		s.t.Fatal(err)
	}
	return known
}

// stored reports whether the site has the article itself, and not only its
// Message-ID in history.
func (s *testSite) stored(id string) bool {
	s.t.Helper()
	_, article := articlestest.Lookup(s.t, s.history, id)
	return article != nil
}

// failingLookups is an article store whose history lookups for offers fail
// while err returns an error.
type failingLookups struct {
	*articles.Store
	err func() error
}

func (s failingLookups) KnownForOffer(ctx context.Context, id string, now time.Time) (bool, error) {
	if err := s.err(); err != nil {
		return false, err
	}
	return s.Store.KnownForOffer(ctx, id, now)
}

// recordedDelivery stands in for outbound delivery: it records the
// Message-IDs queued and the feed they came from.
type recordedDelivery struct {
	mu     sync.Mutex
	queued []string
	filing func()
}

func (d *recordedDelivery) Enqueue(source string, parsed article.Parsed, _ spool.Token, _ time.Time) {
	if d.filing != nil {
		d.filing()
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.queued = append(d.queued, source+" "+parsed.MessageID)
}

func (d *recordedDelivery) ExpireQueues(time.Time) (int, error) { return 0, nil }

func (d *recordedDelivery) list() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.queued...)
}

// feedArticle is a valid article for the carried groups, without dot
// stuffing and terminator, dated now.
func feedArticle(id, newsgroups, body string) string {
	return feedArticleAt(time.Now(), id, newsgroups, body)
}

func feedArticleAt(at time.Time, id, newsgroups, body string) string {
	return "Path: upstream.example!not-for-mail\r\n" +
		"From: Poster <poster@example.net>\r\n" +
		"Newsgroups: " + newsgroups + "\r\n" +
		"Subject: Fixture " + id + "\r\n" +
		"Message-ID: " + id + "\r\n" +
		"Date: " + at.UTC().Format(time.RFC1123Z) + "\r\n" +
		"\r\n" + body
}

// wire is an article as a client sends it: dot-stuffed and terminated.
func wire(raw string) string {
	lines := strings.SplitAfter(raw, "\r\n")
	for i, line := range lines {
		if strings.HasPrefix(line, ".") {
			lines[i] = "." + line
		}
	}
	return strings.Join(lines, "") + ".\r\n"
}

// sessionWait bounds every client read and write of a test session.
const sessionWait = 30 * time.Second

// client is the client end of a session over a net.Pipe.
type client struct {
	t        *testing.T
	raw      net.Conn
	conn     net.Conn
	r        *bufio.Reader
	greeting string // The session's greeting line.
}

// dial starts a session and reads its greeting. With implicit set, the
// session is on an implicit TLS listener and the client handshakes first.
func (s *testSite) dial(implicit bool) *client {
	s.t.Helper()
	return s.dialFrom(nil, implicit)
}

// addressedConn is a connection from an address of the test's choice.
type addressedConn struct {
	net.Conn
	remote net.Addr
}

func (c addressedConn) RemoteAddr() net.Addr { return c.remote }

// dialFrom is dial from the remote address; nil is that of the pipe.
func (s *testSite) dialFrom(remote net.Addr, implicit bool) *client {
	s.t.Helper()
	server, conn := net.Pipe()
	if remote != nil {
		server = addressedConn{server, remote}
	}
	s.t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(sessionWait)); err != nil {
		s.t.Fatal(err)
	}
	s.service.Serve(server, implicit)
	c := &client{t: s.t, raw: conn, conn: conn, r: bufio.NewReader(conn)}
	if implicit {
		c.handshake()
	}
	c.greeting = c.expect(201)
	return c
}

func (c *client) handshake() {
	c.t.Helper()
	secured := tls.Client(c.raw, &tls.Config{
		ServerName: "localhost", RootCAs: fixtures.roots, MinVersion: tls.VersionTLS12,
		// The clock of a synctest bubble is not in the certificate's time.
		Time: func() time.Time { return fixtures.certificate.Leaf.NotBefore.Add(time.Hour) },
	})
	if err := secured.Handshake(); err != nil {
		c.t.Fatal(err)
	}
	c.conn, c.r = secured, bufio.NewReader(secured)
}

// startTLS upgrades a plain session.
func (c *client) startTLS() {
	c.t.Helper()
	c.do("STARTTLS", 382)
	c.handshake()
}

func (c *client) write(data string) {
	c.t.Helper()
	if _, err := io.WriteString(c.conn, data); err != nil {
		c.t.Fatal(err)
	}
}

// writeAsync writes data while the test reads the replies, as a client
// that pipelines its commands does; net.Pipe does not buffer. The returned
// function waits for the write.
func (c *client) writeAsync(data string) (wait func() error) {
	done := make(chan error, 1)
	go func() {
		_, err := io.WriteString(c.conn, data)
		done <- err
	}()
	return func() error { return <-done }
}

// line reads one reply line without its CRLF.
func (c *client) line() string {
	c.t.Helper()
	line, err := c.r.ReadString('\n')
	if err != nil {
		c.t.Fatalf("read reply: %q, %v", line, err)
	}
	text, ok := strings.CutSuffix(line, "\r\n")
	if !ok {
		c.t.Fatalf("reply %q does not end in CRLF", line)
	}
	return text
}

// expect reads a reply and checks its code.
func (c *client) expect(code int) string {
	c.t.Helper()
	line := c.line()
	if !strings.HasPrefix(line, fmt.Sprintf("%03d ", code)) {
		c.t.Fatalf("got reply %q, want %03d", line, code)
	}
	return line
}

// expectLine reads a reply and checks all of it.
func (c *client) expectLine(want string) {
	c.t.Helper()
	if line := c.line(); line != want {
		c.t.Fatalf("got reply %q, want %q", line, want)
	}
}

// do sends a command and checks the code of its reply.
func (c *client) do(command string, code int) string {
	c.t.Helper()
	c.write(command + "\r\n")
	return c.expect(code)
}

// block reads the lines of a multi-line block up to its terminator, with
// dot stuffing undone.
func (c *client) block() []string {
	c.t.Helper()
	var lines []string
	for {
		line := c.line()
		if line == "." {
			return lines
		}
		lines = append(lines, strings.TrimPrefix(line, "."))
	}
}

// doBlock sends a command, checks its reply line, and returns its block.
func (c *client) doBlock(command, reply string) []string {
	c.t.Helper()
	c.write(command + "\r\n")
	c.expectLine(reply)
	return c.block()
}

func (c *client) capabilities() []string {
	c.t.Helper()
	return c.doBlock("CAPABILITIES", "101 Capability list follows")
}

func (c *client) login(user, secret string, code int) {
	c.t.Helper()
	c.do("AUTHINFO USER "+user, 381)
	c.do("AUTHINFO PASS "+secret, code)
}

// closeWait is how soon a session that should end must close its
// connection. It is well under the login deadline, which would close a
// session that has not logged in anyway.
const closeWait = 5 * time.Second

// expectClosed checks that the session closed its connection: the next read
// ends without data, and not by the client's deadline.
func (c *client) expectClosed() {
	c.t.Helper()
	// A pipe the session already closed refuses the deadline.
	if err := c.raw.SetReadDeadline(time.Now().Add(closeWait)); errors.Is(err, io.ErrClosedPipe) {
		return
	} else if err != nil {
		c.t.Fatal(err)
	}
	line, err := c.r.ReadString('\n')
	var timeout net.Error
	if err == nil || errors.As(err, &timeout) && timeout.Timeout() {
		c.t.Fatalf("session stayed open: %q, %v", line, err)
	}
}
