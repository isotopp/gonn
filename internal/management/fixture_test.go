package management_test

import (
	"crypto/sha256"
	"crypto/tls"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/isotopp/gonn/internal/admins"
	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/handbooks"
	"github.com/isotopp/gonn/internal/management"
	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/web"
)

// fixtureVerifier is a verifier of "fixture-secret". The fake verifier of
// the harness ignores it; only TestTheDefaultVerifierChecksTheSecret hashes.
const fixtureVerifier = "$argon2id$v=19$m=65536,t=3,p=1$4SguUg7w4jHUV+aFnDw8SA$9ymk1xUDrpQVFJde7AZyMTBSGinSW9aSjyES+G+oSm0"

// The logins of the fixture registry and the secrets the fake verifier
// accepts for them.
const (
	feedLogin      = "feed-login" // upstream's inbound login
	feedSecret     = "feed-secret"
	operatorLogin  = "operator-login" // upstream's dedicated management login
	operatorSecret = "operator-secret"
	downLogin      = "down-inbound" // down's inbound login
	downSecret     = "down-secret"
	// holdSecret makes the fake verifier wait until the harness releases it.
	holdSecret = "hold"
)

// TestMain discards the log: the failed logins the tests make are logged
// as warnings.
func TestMain(m *testing.M) {
	slog.SetDefault(slog.New(slog.DiscardHandler))
	os.Exit(m.Run())
}

// fakeDaemon is the daemon state behind Options.Locked.
type fakeDaemon struct {
	mu        sync.Mutex
	registry  peers.Registry
	web       site.WebSettings
	peerRoot  string
	published int
	// sections counts the Locked calls; inside, before the handler's
	// function runs, onSection is called with the count, under the lock.
	sections  int
	onSection func(section int, d *fakeDaemon)
}

func (f *fakeDaemon) locked(fn func(management.Daemon)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sections++
	if f.onSection != nil {
		f.onSection(f.sections, f)
	}
	fn(management.Daemon{
		Registry: f.registry, Web: f.web, PeerRoot: f.peerRoot,
		PublishRegistry: func(next peers.Registry) {
			f.registry = next
			f.published++
		},
	})
}

// publications is the number of registries the handlers published.
func (f *fakeDaemon) publications() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.published
}

// set changes the daemon state under its lock.
func (f *fakeDaemon) set(change func(*fakeDaemon)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

// fakeVerifier accepts the secret it holds for a login name, and counts
// its calls, the hashes a real verifier would compute.
type fakeVerifier struct {
	mu      sync.Mutex
	secrets map[string]string
	calls   atomic.Int32
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

// unblock lets every held verification, and any later one, go on.
func (v *fakeVerifier) unblock() { v.once.Do(func() { close(v.release) }) }

func (v *fakeVerifier) verify(credential peers.ManagementCredential, secret string) bool {
	v.calls.Add(1)
	if secret == holdSecret {
		v.entered <- struct{}{}
		<-v.release
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	want, found := v.secrets[credential.Username]
	return credential.Username != "" && found && secret == want
}

func (v *fakeVerifier) setSecret(name, secret string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.secrets[name] = secret
}

// harness is a management Service on a loopback HTTPS listener, with a
// fake daemon and a fake verifier.
type harness struct {
	t         *testing.T
	daemon    *fakeDaemon
	verifier  *fakeVerifier
	admission *admission.Service
	service   *management.Service
	site      string
	base      string
	client    *http.Client
	// proxies are the trusted proxies, and adminApp whether the admin interface is
	// on, from the next reload on.
	proxies  string
	adminApp bool
}

// fixtureRegistry has upstream, with an inbound and a dedicated login and
// a subscription, and down, with an inbound login.
func fixtureRegistry(t *testing.T) peers.Registry {
	t.Helper()
	effective, err := peers.CompileEffectiveSubscription("local.*", "local.alpha,local.alpha.*")
	if err != nil {
		t.Fatal(err)
	}
	registry, err := peers.NewRegistry([]peers.Peer{
		{
			Name:            "upstream",
			Inbound:         &peers.Inbound{Username: feedLogin, Verifier: fixtureVerifier},
			ManagementUsers: []peers.ManagementUser{{Username: operatorLogin, Verifier: fixtureVerifier}},
			Subscription:    peers.Subscription{Allowed: "local.*", Requested: "local.alpha,local.alpha.*", Effective: effective},
		},
		{Name: "down", Inbound: &peers.Inbound{Username: downLogin, Verifier: fixtureVerifier}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return registry
}

// fixtureGroups is the carried catalogue: three local groups and one other.
var fixtureGroups = []string{"local.alpha", "local.beta", "local.gamma", "other.misc"}

func catalogue(t *testing.T, names ...string) groups.Catalogue {
	t.Helper()
	var entries []groups.Group
	for _, name := range names {
		entries = append(entries, groups.Group{Name: name})
	}
	c, err := groups.NewCatalogue(entries)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// fixtureHandbook is a small handbook, since each harness makes its pages.
var fixtureHandbook = handbooks.Handbook{
	Name: "cooking", Title: "Cookery book", Readers: "For people who cook.", Source: "manuals/cooking",
	Files: fstest.MapFS{
		"README.md":        {Data: []byte("# Start")},
		"soups/01-leek.md": {Data: []byte("# Leek soup\n\n![The pot](pot.svg)")},
		"soups/pot.svg":    {Data: []byte("<svg/>")},
		"tools/oven.conf":  {Data: []byte("heat <high>\n")},
	},
}

// newHarness starts a Service. options may change the Options, for
// example to drop the fake verifier or set a login failure counter.
func newHarness(t *testing.T, options ...func(*management.Options)) *harness {
	t.Helper()
	siteDir := t.TempDir()
	peerRoot := filepath.Join(siteDir, "peers")
	for _, name := range []string{"upstream", "down"} {
		if err := os.MkdirAll(filepath.Join(peerRoot, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	h := &harness{
		t:      t,
		site:   siteDir,
		daemon: &fakeDaemon{registry: fixtureRegistry(t), peerRoot: peerRoot},
		verifier: &fakeVerifier{
			secrets: map[string]string{feedLogin: feedSecret, operatorLogin: operatorSecret, downLogin: downSecret},
			entered: make(chan struct{}, 16),
			release: make(chan struct{}),
		},
	}
	h.admission = admission.New(admission.Options{Site: siteDir, Groups: catalogue(t, fixtureGroups...)})

	// httptest provides a loopback certificate and a client that trusts it.
	certificates := httptest.NewUnstartedServer(http.NotFoundHandler())
	certificates.StartTLS()
	t.Cleanup(certificates.Close)
	certificate := certificates.TLS.Certificates[0]
	transport := certificates.Client().Transport.(*http.Transport).Clone()
	transport.DisableKeepAlives = true
	t.Cleanup(transport.CloseIdleConnections)
	h.client = &http.Client{
		Transport: transport, Timeout: time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	opts := management.Options{
		Site:        siteDir,
		Certificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return &certificate, nil },
		Locked:      h.daemon.locked,
		Started:     time.Now(),
		Admission:   h.admission,
		VerifyLogin: h.verifier.verify,
		PeersApp:    web.Peers,
		ReadersApp:  web.Readers,
		AdminApp:    web.Admin,
		Admins:      new(admins.Registry),
		Handbooks:   []handbooks.Handbook{fixtureHandbook},
	}
	for _, option := range options {
		option(&opts)
	}
	h.service = management.New(opts)
	h.reload(true, false)
	t.Cleanup(func() {
		h.verifier.unblock()
		h.service.Close()
	})
	h.base = "https://" + h.service.Address()
	return h
}

// reload switches the web apps as a reload of the daemon does: it
// changes the daemon's settings and commits the listener in one step.
func (h *harness) reload(peersApp, readersApp bool) {
	h.t.Helper()
	settings := site.WebSettings{Enabled: true, Address: "127.0.0.1:0", Peers: peersApp, Readers: readersApp, Admin: h.adminApp, TrustedProxies: h.proxies}
	change, err := h.service.PrepareHTTPS(settings)
	if err != nil {
		h.t.Fatal(err)
	}
	h.daemon.set(func(d *fakeDaemon) {
		d.web = settings
		change.Commit()
	})
}

// setTokenFile sets metrics.token-file as a reload of the daemon does.
func (h *harness) setTokenFile(name string) {
	h.t.Helper()
	change, err := h.service.PrepareMetrics(site.MetricsSettings{TokenFile: name})
	if err != nil {
		h.t.Fatal(err)
	}
	change.Commit()
}

// reply is an HTTP reply, read whole.
type reply struct {
	status int
	header http.Header
	body   string
}

// text is the reply's status, headers other than Date, and body, to
// compare replies.
func (r reply) text() string {
	var out strings.Builder
	fmt.Fprintf(&out, "%d\n", r.status)
	for _, name := range slices.Sorted(maps.Keys(r.header)) {
		if name != "Date" {
			fmt.Fprintf(&out, "%s: %s\n", name, strings.Join(r.header.Values(name), ", "))
		}
	}
	return out.String() + "\n" + r.body
}

// request describes one request to the harness.
type request struct {
	method, path string
	// name and secret are the Basic credentials; no name sends none.
	name, secret string
	header       http.Header
	body         io.Reader
}

func (h *harness) do(req request) reply {
	h.t.Helper()
	got, err := h.try(req)
	if err != nil {
		h.t.Fatal(err)
	}
	return got
}

func (h *harness) try(req request) (reply, error) {
	method := req.method
	if method == "" {
		method = http.MethodGet
	}
	r, err := http.NewRequestWithContext(h.t.Context(), method, h.base+req.path, req.body)
	if err != nil {
		return reply{}, err
	}
	if req.name != "" {
		r.SetBasicAuth(req.name, req.secret)
	}
	for name, values := range req.header {
		for _, value := range values {
			r.Header.Add(name, value)
		}
	}
	resp, err := h.client.Do(r)
	if err != nil {
		return reply{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return reply{status: resp.StatusCode, header: resp.Header, body: string(body)}, err
}

// subscriptionPath is the subscription route of a peer.
func subscriptionPath(peer string) string { return "/peers/api/v1/" + peer + "/subscription" }

// statisticsPath is the statistics route of a peer.
func statisticsPath(peer string) string { return "/peers/api/v1/" + peer + "/statistics" }

// strongTag is the ETag the API gives a body: the quoted SHA-256 of it.
func strongTag(body string) string { return fmt.Sprintf("\"%x\"", sha256.Sum256([]byte(body))) }
