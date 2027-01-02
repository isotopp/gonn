package readerapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/readerapi"
	"github.com/isotopp/gonn/internal/storage"
	"github.com/isotopp/gonn/internal/userdb"
	"github.com/isotopp/gonn/internal/weblogin"
)

const (
	username = "alice"
	// secret and verifier belong together. Writing the accounts with a
	// ready verifier saves hashing the password in each test.
	secret        = "correct horse"
	verifier      = "$argon2id$v=19$m=65536,t=3,p=1$f+4CxKlQXqGk1wykG6SiiQ$Nv4l81CL3W2nviVSLvQ2m29RqawykSyEKPZzPzqxsMM"
	otherVerifier = "$argon2id$v=19$m=65536,t=3,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	accountID     = "f6f2859421fa0b73e7ce6e4432b2e1af"

	clientAddress = "192.0.2.7"
	sessionPath   = readerapi.Prefix + "session"
	loginBody     = `{"username":"` + username + `","password":"` + secret + `"}`
)

// noStorage is the storage of a site without a buffer.
var noStorage = storage.Fixed(storage.Configuration{}, nil, nil)

// api is the interface on an HTTPS server in the fake network and time of a
// synctest bubble, with one account.
type api struct {
	t        *testing.T
	dir      string
	core     *reader.Service
	settings reader.Settings
	articles watermarks
	users    *userdb.Set
	logins   *weblogin.Gate
	client   *http.Client
	// remote is the address the requests come from.
	remote string
	// writer, when set, stands between the interface and its client.
	writer func(http.ResponseWriter) http.ResponseWriter
}

// test runs a test in parallel with the others, and testAlone one that needs
// the log.
func test(t *testing.T, run func(*testing.T, *api)) {
	t.Helper()
	t.Parallel()
	testAlone(t, run)
}

func testAlone(t *testing.T, run func(*testing.T, *api)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		a := &api{t: t, dir: t.TempDir(), remote: clientAddress + ":4000"}
		motd, err := reader.ParseMotd([]byte("Welcome.\n"))
		if err != nil {
			t.Fatal(err)
		}
		a.articles = make(watermarks)
		a.core = reader.New(reader.Options{Articles: a.articles, Storage: noStorage}, reader.Settings{})
		a.settings.Motd = motd
		a.account("verifier: " + verifier)
		a.users = userdb.Open(filepath.Join(a.dir, "users"))
		defer func() {
			if err := a.users.Close(); err != nil {
				t.Error(err)
			}
		}()
		a.logins = weblogin.New(loginguard.New(loginguard.Options{DelayAfter: 2, LockoutAfter: 4}, nil, nil), nil)
		a.logins.SetWait(20 * time.Second)
		handler := readerapi.New(readerapi.Options{Readers: a.core, Users: a.users, Logins: a.logins})
		server := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.RemoteAddr = a.remote
			if a.writer != nil {
				w = a.writer(w)
			}
			handler.ServeHTTP(patient{w}, r)
		}))
		a.client = server.Client()
		defer server.Close()
		run(t, a)
	})
}

// patient is a connection without deadlines. Tests of what is held during a
// call wait until an unused database is closed, longer than a call may take.
type patient struct{ http.ResponseWriter }

func withPatience(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(patient{w}, r) })
}

// account replaces the accounts by alice's with the given lines of
// readers.yaml, or by none.
func (a *api) account(lines ...string) {
	a.t.Helper()
	text := "users: []\n"
	if len(lines) > 0 {
		text = "users:\n  - username: " + username + "\n    account-id: " + accountID + "\n    groups: local.*\n"
		for _, line := range lines {
			text += "    " + line + "\n"
		}
	}
	if err := os.WriteFile(filepath.Join(a.dir, reader.AccountsFile), []byte(text), 0o600); err != nil {
		a.t.Fatal(err)
	}
	accounts, err := reader.ReadAccounts(a.dir)
	if err != nil {
		a.t.Fatal(err)
	}
	a.settings.Accounts = accounts
	a.core.Publish(a.settings)
}

// reply is an HTTP reply, read whole.
type reply struct {
	status  int
	header  http.Header
	cookies []*http.Cookie
	body    string
}

// text is the reply as it looks to a client, without the time.
func (r reply) text() string {
	header := maps.Clone(r.header)
	header.Del("Date")
	return fmt.Sprint(r.status, header, r.body)
}

// code is the code of an error reply.
func (r reply) code(t *testing.T) string {
	t.Helper()
	var body struct {
		Error struct{ Code, Text string }
	}
	if err := json.Unmarshal([]byte(r.body), &body); err != nil || body.Error.Code == "" || body.Error.Text == "" {
		t.Fatalf("%d without an error's code and text: %q", r.status, r.body)
	}
	return body.Error.Code
}

// do sends a request. Each header is "Name: value". A body goes out as JSON
// unless a header says otherwise.
func (a *api) do(method, path, body string, headers ...string) reply {
	a.t.Helper()
	r, err := http.NewRequestWithContext(a.t.Context(), method, "https://news.example"+path, strings.NewReader(body))
	if err != nil {
		a.t.Fatal(err)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for i, header := range headers {
		name, value, _ := strings.Cut(header, ": ")
		if name == "Content-Type" || !slices.ContainsFunc(headers[:i], func(h string) bool { return strings.HasPrefix(h, name+": ") }) {
			r.Header.Del(name)
		}
		r.Header.Add(name, value)
	}
	resp, err := a.client.Do(r)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		a.t.Fatal(err)
	}
	return reply{resp.StatusCode, resp.Header, resp.Cookies(), string(data)}
}

// login logs in and returns the Cookie header for the next requests.
func (a *api) login() string {
	a.t.Helper()
	got := a.do("POST", sessionPath, loginBody)
	if got.status != http.StatusOK || len(got.cookies) != 1 {
		a.t.Fatalf("login: %s", got.text())
	}
	return cookieHeader(got.cookies[0])
}

func cookieHeader(cookie *http.Cookie) string { return "Cookie: " + cookie.Name + "=" + cookie.Value }

// expect sends a request and checks its status and, for an error, its code.
func (a *api) expect(status int, code, method, path, body string, headers ...string) reply {
	a.t.Helper()
	got := a.do(method, path, body, headers...)
	if got.status != status {
		a.t.Fatalf("%s %s = %s; want %d", method, path, got.text(), status)
	}
	if code != "" && got.code(a.t) != code {
		a.t.Fatalf("%s %s = %s; want the code %s", method, path, got.text(), code)
	}
	return got
}

// files are the names in the directory of the databases.
func (a *api) files() []string {
	a.t.Helper()
	entries, err := os.ReadDir(filepath.Join(a.dir, "users"))
	if err != nil && !os.IsNotExist(err) {
		a.t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

var trustedProxy = netip.MustParsePrefix("10.0.0.0/8")

// logged collects the log. Only tests that do not run in parallel use it.
func logged(t *testing.T) *bytes.Buffer {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	return &log
}

func TestMain(m *testing.M) {
	slog.SetDefault(slog.New(slog.DiscardHandler))
	// Posting looks up the name of the client. The tests ask no name server.
	// The first lookup makes a channel that all bubbles use, so it is here.
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("no name server")
	}}
	_, _ = net.DefaultResolver.LookupAddr(context.Background(), clientAddress)
	os.Exit(m.Run())
}
