package adminapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/admins"
	"github.com/isotopp/gonn/internal/attention"
	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/metrichistory"
	"github.com/isotopp/gonn/internal/weblogin"
	"github.com/isotopp/gonn/internal/webserver"
)

const (
	// secret and verifier belong together, which saves a hash in each test.
	secret        = "correct horse"
	verifier      = "$argon2id$v=19$m=65536,t=3,p=1$f+4CxKlQXqGk1wykG6SiiQ$Nv4l81CL3W2nviVSLvQ2m29RqawykSyEKPZzPzqxsMM"
	otherVerifier = "$argon2id$v=19$m=65536,t=3,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

	build     = "index-abc"
	loginBody = `{"name":"kris","password":"` + secret + `"}`
	jsonType  = "Content-Type: application/json"
)

func TestMain(m *testing.M) {
	slog.SetDefault(slog.New(slog.DiscardHandler))
	os.Exit(m.Run())
}

// ran is an action that the stand-in for the daemon ran.
type ran struct {
	account string
	control.Request
}

// api is the interface on an HTTPS server with the times of the real one, in the fake
// network and time of a synctest bubble. kris has full access, and zoe is read-only.
type api struct {
	t        *testing.T
	service  *Service
	accounts *admins.Registry
	client   *http.Client

	mu   sync.Mutex
	runs []ran
	// act, if set, is what the daemon does.
	act func(control.Request) (control.Response, error)
	// long, if set, does it instead, for a test that needs the context.
	long func(context.Context, control.Request) (control.Response, error)
	// stop ends the context of the actions.
	stop context.CancelFunc
	// history, if set, answers instead of an empty one.
	history func(metrichistory.Query) (metrichistory.Answer, error)
}

func test(t *testing.T, run func(*testing.T, *api)) {
	t.Helper()
	t.Parallel()
	testAlone(t, run)
}

// testAlone is for a test that needs the log.
func testAlone(t *testing.T, run func(*testing.T, *api)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		a := &api{t: t, accounts: new(admins.Registry)}
		a.publish(nil)
		logins := weblogin.New(loginguard.New(loginguard.Options{DelayAfter: 2, LockoutAfter: 4}, nil, nil), nil)
		logins.SetWait(20 * time.Second)
		ctx, stop := context.WithCancel(t.Context())
		a.stop = stop
		a.service = New(Options{
			Accounts: a.accounts, Logins: logins, Builds: []string{build}, Context: ctx, Act: a.runAction,
			Site:      func() any { return map[string]string{"name": "news.example.net"} },
			Attention: func(context.Context) (attention.List, error) { return attention.List{Items: []attention.Item{}}, nil },
			Overview:  func(context.Context) any { return map[string][]string{"peers": {}} },
			History: func(_ context.Context, q metrichistory.Query) (metrichistory.Answer, error) {
				if a.history == nil {
					return metrichistory.Answer{}, metrichistory.ErrUnavailable
				}
				return a.history(q)
			},
			Connected: func() Connected { return Connected{InboundPeers: 2, OutboundPeers: 3, Readers: 1, WebReaders: 4} },
		})
		a.service.Offer(true)
		server := httptest.NewTestServer(t, nil)
		server.Config = webserver.New(a.service)
		a.client = server.Client()
		defer func() {
			server.Close()
			stop()
			a.service.Wait()
			if n := len(a.service.places); n != 0 {
				t.Errorf("%d places are still taken", n)
			}
		}()
		run(t, a)
	})
}

// publish replaces the accounts, after change, if it is set, has changed them.
func (a *api) publish(change func(admins.Accounts)) {
	accounts := admins.Accounts{
		"kris": {Name: "kris", Verifier: verifier, Access: admins.Full},
		"zoe":  {Name: "zoe", Verifier: verifier, Access: admins.ReadOnly},
	}
	if change != nil {
		change(accounts)
	}
	a.accounts.Publish(accounts)
}

func (a *api) runAction(ctx context.Context, account string, req control.Request) (control.Response, error) {
	a.mu.Lock()
	a.runs = append(a.runs, ran{account, req})
	act, long := a.act, a.long
	a.mu.Unlock()
	if long != nil {
		return long(ctx, req)
	}
	if act != nil {
		return act(req)
	}
	return control.Response{Data: json.RawMessage(`{"ran":"` + req.Action + `"}`)}, nil
}

func (a *api) ran() []ran {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.runs
}

type reply struct {
	status  int
	header  http.Header
	cookies []*http.Cookie
	body    string
}

func (r reply) text() string {
	header := maps.Clone(r.header)
	header.Del("Date")
	return fmt.Sprint(r.status, header, r.body)
}

func (r reply) code() string {
	var body errorAnswer
	if json.Unmarshal([]byte(r.body), &body) != nil || body.Error.Text == "" {
		return ""
	}
	return body.Error.Code
}

// try sends a request with the build. Each header is "Name: value", and replaces that
// one if it is empty.
func (a *api) try(ctx context.Context, method, path string, body io.Reader, headers ...string) (reply, error) {
	r, err := http.NewRequestWithContext(ctx, method, "https://news.example"+Prefix+path, body)
	if err != nil {
		return reply{}, err
	}
	r.Header.Set(BuildHeader, build)
	for _, header := range headers {
		name, value, _ := strings.Cut(header, ": ")
		r.Header.Set(name, value)
	}
	resp, err := a.client.Do(r)
	if err != nil {
		return reply{}, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	return reply{resp.StatusCode, resp.Header, resp.Cookies(), string(data)}, err
}

// expect sends a request, and checks the status and, for an error, the code.
func (a *api) expect(status int, code, method, path, body string, headers ...string) reply {
	a.t.Helper()
	got, err := a.try(a.t.Context(), method, path, strings.NewReader(body), headers...)
	if err != nil {
		a.t.Fatal(err)
	}
	if got.status != status || got.code() != code {
		a.t.Fatalf("%s %s = %s; want %d %s", method, path, got.text(), status, code)
	}
	return got
}

func cookieHeader(cookie *http.Cookie) string { return "Cookie: " + cookie.Name + "=" + cookie.Value }

// login returns the header with the cookie of a new session.
func (a *api) login(name string) string {
	a.t.Helper()
	got := a.expect(200, "", "POST", "session", strings.Replace(loginBody, "kris", name, 1), jsonType)
	return cookieHeader(got.cookies[0])
}

// session makes a session of the identity without the login, which costs a hash.
func (a *api) session(identity admins.Identity) string {
	a.t.Helper()
	secret, _, err := a.service.sessions.begin(identity)
	if err != nil {
		a.t.Fatal(err)
	}
	return "Cookie: " + cookieName + "=" + secret
}

func (a *api) identity(name string) admins.Identity {
	a.t.Helper()
	identity, ok := a.accounts.Login(name, secret)
	if !ok {
		a.t.Fatal("no login")
	}
	return identity
}

func logged(t *testing.T) *bytes.Buffer {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	return &log
}
