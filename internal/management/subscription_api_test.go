package management_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/isotopp/gonn/internal/management"
	"github.com/isotopp/gonn/internal/peers"
)

// get reads upstream's subscription as its inbound login.
func (h *harness) get() (management.SubscriptionAPIView, string) {
	h.t.Helper()
	got := h.do(request{path: subscriptionPath("upstream"), name: feedLogin, secret: feedSecret})
	if got.status != http.StatusOK {
		h.t.Fatalf("GET subscription = %d: %s", got.status, got.body)
	}
	return decodeView(h.t, got)
}

// put saves a requested subscription for upstream, with the If-Match
// values given, as its inbound login.
func (h *harness) put(body string, matches ...string) reply {
	h.t.Helper()
	header := http.Header{"Content-Type": {"application/json"}}
	if len(matches) > 0 {
		header["If-Match"] = matches
	}
	return h.do(request{
		method: http.MethodPut, path: subscriptionPath("upstream"), name: feedLogin, secret: feedSecret,
		header: header, body: strings.NewReader(body),
	})
}

// decodeView decodes a 200 reply, and checks its media type and strong
// ETag.
func decodeView(t *testing.T, got reply) (management.SubscriptionAPIView, string) {
	t.Helper()
	if kind := got.header.Get("Content-Type"); kind != "application/json" {
		t.Fatalf("Content-Type = %q", kind)
	}
	tag := got.header.Get("ETag")
	if want := strongTag(got.body); tag != want {
		t.Fatalf("ETag = %q, want the hash of the body %q", tag, want)
	}
	var view management.SubscriptionAPIView
	if err := json.Unmarshal([]byte(got.body), &view); err != nil {
		t.Fatal(err)
	}
	return view, tag
}

func (h *harness) peerFile(name string) string {
	return filepath.Join(h.daemon.peerRoot, "upstream", name)
}

// readYAML reads a YAML file.
func readYAML[T any](t *testing.T, filename string) T {
	t.Helper()
	data, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	var doc T
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestGetShowsTheSubscriptionAndItsCarriedGroups(t *testing.T) {
	h := newHarness(t)
	view, _ := h.get()
	want := management.SubscriptionAPIView{
		SubscriptionView: management.SubscriptionView{
			Allowed: "local.*", Requested: "local.alpha,local.alpha.*",
			Effective: management.EffectiveSubscriptionFile{Allowed: "local.*", Requested: "local.alpha,local.alpha.*"},
		},
		EffectiveGroups: []string{"local.alpha"},
	}
	if view.SubscriptionView != want.SubscriptionView || !slices.Equal(view.EffectiveGroups, want.EffectiveGroups) {
		t.Fatalf("GET = %+v, want %+v", view, want)
	}

	// With no group selected the list is empty, not null.
	h.daemon.set(func(d *fakeDaemon) {
		peer, _ := d.registry.Lookup("upstream")
		peer.Subscription.Effective, _ = peers.CompileEffectiveSubscription("local.*", "none.*")
		d.registry, _ = d.registry.WithPeer(peer)
	})
	got := h.do(request{path: subscriptionPath("upstream"), name: feedLogin, secret: feedSecret})
	if !strings.Contains(got.body, `"effectiveGroups":[]`) {
		t.Fatalf("a subscription selecting nothing = %s", got.body)
	}
}

func TestOnlyGetAndPutAreAllowed(t *testing.T) {
	h := newHarness(t)
	for _, method := range []string{http.MethodPost, http.MethodDelete, http.MethodPatch} {
		got := h.do(request{method: method, path: subscriptionPath("upstream"), name: feedLogin, secret: feedSecret})
		if got.status != http.StatusMethodNotAllowed || got.header.Get("Allow") != "GET, PUT" {
			t.Errorf("%s = %d, Allow %q; want 405 and GET, PUT", method, got.status, got.header.Get("Allow"))
		}
	}
	// The login is checked first.
	if got := h.do(request{method: http.MethodPost, path: subscriptionPath("upstream")}); got.status != http.StatusUnauthorized {
		t.Errorf("POST without a login = %d, want 401", got.status)
	}
}

func TestAPutNeedsTheCurrentStrongETag(t *testing.T) {
	h := newHarness(t)
	before, tag := h.get()
	const body = `{"requested":"local.beta"}`
	for _, c := range []struct {
		name    string
		matches []string
		want    int
	}{
		{"no If-Match", nil, http.StatusPreconditionRequired},
		{"a wildcard", []string{"*"}, http.StatusPreconditionFailed},
		{"a weak tag", []string{"W/" + tag}, http.StatusPreconditionFailed},
		{"a list", []string{tag + ", " + tag}, http.StatusPreconditionFailed},
		{"two headers", []string{tag, tag}, http.StatusPreconditionFailed},
		{"another tag", []string{strongTag("something else")}, http.StatusPreconditionFailed},
		{"an unquoted tag", []string{strings.Trim(tag, `"`)}, http.StatusPreconditionFailed},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := h.put(body, c.matches...); got.status != c.want {
				t.Fatalf("PUT with If-Match %q = %d, want %d: %s", c.matches, got.status, c.want, got.body)
			}
		})
	}
	if after, again := h.get(); again != tag || after.Requested != before.Requested {
		t.Fatalf("rejected PUTs changed the subscription: %+v %q", after, again)
	}
	if h.daemon.publications() != 0 {
		t.Fatal("a rejected PUT published a registry")
	}
}

func TestAPutBodyIsOneObjectWithARequestedString(t *testing.T) {
	h := newHarness(t)
	_, tag := h.get()
	for _, c := range []struct {
		name, contentType, body string
		want                    int
	}{
		{"another media type", "text/plain", `{"requested":"local.beta"}`, http.StatusUnsupportedMediaType},
		{"no media type", "", `{"requested":"local.beta"}`, http.StatusUnsupportedMediaType},
		{"another field", "application/json", `{"requested":"local.beta","allowed":"*"}`, http.StatusBadRequest},
		{"only another field", "application/json", `{"allowed":"*"}`, http.StatusBadRequest},
		{"a duplicate field", "application/json", `{"requested":"local.alpha","requested":"local.beta"}`, http.StatusBadRequest},
		{"null", "application/json", `{"requested":null}`, http.StatusBadRequest},
		{"a number", "application/json", `{"requested":1}`, http.StatusBadRequest},
		{"an array", "application/json", `["requested"]`, http.StatusBadRequest},
		{"trailing data", "application/json", `{"requested":"local.beta"} {}`, http.StatusBadRequest},
		{"an empty body", "application/json", ``, http.StatusBadRequest},
		{"an invalid pattern", "application/json", `{"requested":"local..beta,["}`, http.StatusBadRequest},
		{"too large", "application/json", `{"requested":"` + strings.Repeat("a", 64<<10) + `"}`, http.StatusRequestEntityTooLarge},
	} {
		t.Run(c.name, func(t *testing.T) {
			header := http.Header{"If-Match": {tag}}
			if c.contentType != "" {
				header.Set("Content-Type", c.contentType)
			}
			got := h.do(request{
				method: http.MethodPut, path: subscriptionPath("upstream"), name: feedLogin, secret: feedSecret,
				header: header, body: strings.NewReader(c.body),
			})
			if got.status != c.want {
				t.Fatalf("PUT %.40q = %d, want %d: %s", c.body, got.status, c.want, got.body)
			}
		})
	}
	// A stale tag is reported before a bad body.
	if got := h.put(`{"allowed":"*"}`, strongTag("stale")); got.status != http.StatusPreconditionFailed {
		t.Fatalf("a bad body with a stale tag = %d, want 412", got.status)
	}
	if _, again := h.get(); again != tag || h.daemon.publications() != 0 {
		t.Fatal("a rejected body changed the subscription")
	}
}

// The refusals of a body, byte for byte. The body is read piece by piece: what is wrong
// first decides, and only the field requested, spelled so, is taken.
func TestTheRefusalsOfAPutBody(t *testing.T) {
	const (
		badBody  = "expected a JSON object containing only a requested string\n"
		tooLarge = "http: request body too large\n"
	)
	h := newHarness(t)
	// A field that is wrong is refused before the body has ended. For a client that keeps
	// its connection, the server then reads the rest first. Otherwise it closes at once,
	// and a slow client fails to send the rest and never sees the answer.
	h.client.Transport.(*http.Transport).DisableKeepAlives = false
	_, tag := h.get()
	long := strings.Repeat("a", 64<<10)
	for _, c := range []struct {
		name, contentType, body string
		status                  int
		want                    string
	}{
		{"another media type", "text/plain", `{"requested":"local.beta"}`, http.StatusUnsupportedMediaType, "Content-Type must be application/json\n"},
		{"an empty object", "application/json", `{}`, http.StatusBadRequest, badBody},
		{"another spelling", "application/json", `{"Requested":"local.beta"}`, http.StatusBadRequest, badBody},
		{"half", "application/json", `{"requested":"local.beta"`, http.StatusBadRequest, badBody},
		{"rubbish after it", "application/json", `{"requested":"local.beta"} x`, http.StatusBadRequest, badBody},
		{"too large", "application/json", `{"requested":"` + long + `"}`, http.StatusRequestEntityTooLarge, tooLarge},
		{"too large after it", "application/json", `{"requested":"local.beta"}` + strings.Repeat(" ", 64<<10), http.StatusRequestEntityTooLarge, tooLarge},
		{"another field that is too large", "application/json", `{"allowed":"` + long + `"}`, http.StatusBadRequest, badBody},
	} {
		got := h.do(request{
			method: http.MethodPut, path: subscriptionPath("upstream"), name: feedLogin, secret: feedSecret,
			header: http.Header{"If-Match": {tag}, "Content-Type": {c.contentType}}, body: strings.NewReader(c.body),
		})
		if got.status != c.status || got.body != c.want || got.header.Get("Content-Type") != "text/plain; charset=utf-8" {
			t.Errorf("%s = %d %q, %v; want %d %q", c.name, got.status, got.body, got.header, c.status, c.want)
		}
	}
}

func TestAPutSavesTheRequestWithinTheActiveLimit(t *testing.T) {
	h := newHarness(t)
	// An operator's hand edit of the limit is not active before a reload:
	// the edit is based on the limit in effect.
	const staged = "groups: other.*\n"
	if err := os.WriteFile(h.peerFile(management.PeerAllowedFile), []byte(staged), 0o600); err != nil {
		t.Fatal(err)
	}
	// After a restart the registry shows the staged limit as the source,
	// and keeps the committed one in effect.
	h.daemon.set(func(d *fakeDaemon) {
		peer, _ := d.registry.Lookup("upstream")
		peer.Subscription.Allowed = "other.*"
		d.registry, _ = d.registry.WithPeer(peer)
	})
	_, tag := h.get()
	got := h.put(`{"requested":"local.beta,local.gamma,other.misc"}`, tag)
	if got.status != http.StatusOK {
		t.Fatalf("PUT = %d: %s", got.status, got.body)
	}
	saved, savedTag := decodeView(t, got)
	if savedTag == tag {
		t.Fatal("the saved subscription kept the old ETag")
	}
	wantEffective := management.EffectiveSubscriptionFile{Allowed: "local.*", Requested: "local.beta,local.gamma,other.misc"}
	if saved.Requested != "local.beta,local.gamma,other.misc" || saved.Allowed != "other.*" || saved.Effective != wantEffective {
		t.Fatalf("PUT returned %+v", saved)
	}
	if !slices.Equal(saved.EffectiveGroups, []string{"local.beta", "local.gamma"}) {
		t.Fatalf("effective groups = %v, want the carried groups of both", saved.EffectiveGroups)
	}
	if fresh, freshTag := h.get(); freshTag != savedTag || fresh.Requested != saved.Requested {
		t.Fatalf("GET after PUT = %+v %q, want what PUT returned", fresh, freshTag)
	}

	if h.daemon.publications() != 1 {
		t.Fatalf("published %d registries, want 1", h.daemon.publications())
	}
	if got := readYAML[management.SubscriptionPatterns](t, h.peerFile(management.PeerRequestedFile)); got.Groups != saved.Requested {
		t.Errorf("requested file = %+v", got)
	}
	if got := readYAML[management.EffectiveSubscriptionFile](t, h.peerFile(management.PeerEffectiveFile)); got != wantEffective {
		t.Errorf("effective file = %+v, want %+v", got, wantEffective)
	}
	if data, err := os.ReadFile(h.peerFile(management.PeerAllowedFile)); err != nil || string(data) != staged {
		t.Errorf("the PUT changed the staged limit: %q, %v", data, err)
	}

	// The old tag is now stale.
	if got := h.put(`{"requested":"local.alpha"}`, tag); got.status != http.StatusPreconditionFailed {
		t.Fatalf("a PUT with the replaced tag = %d, want 412", got.status)
	}
}

func TestAnOperatorChangeMakesTheTagStale(t *testing.T) {
	h := newHarness(t)
	_, tag := h.get()
	h.daemon.set(func(d *fakeDaemon) {
		peer, _ := d.registry.Lookup("upstream")
		peer.Subscription.Allowed = "local.alpha"
		peer.Subscription.Effective, _ = peers.CompileEffectiveSubscription("local.alpha", "local.alpha")
		d.registry, _ = d.registry.WithPeer(peer)
	})
	if got := h.put(`{"requested":"local.beta"}`, tag); got.status != http.StatusPreconditionFailed {
		t.Fatalf("PUT after a new limit = %d, want 412", got.status)
	}
}

// The ETag covers the carried groups the subscription selects: a new
// matching group changes it, another group does not.
func TestTheTagFollowsTheSelectedCarriedGroups(t *testing.T) {
	h := newHarness(t)
	_, tag := h.get()
	h.reloadGroups(append(slices.Clone(fixtureGroups), "other.new"))
	if _, again := h.get(); again != tag {
		t.Fatal("a group the subscription does not select changed the ETag")
	}
	h.reloadGroups(append(slices.Clone(fixtureGroups), "other.new", "local.alpha.new"))
	view, again := h.get()
	if again == tag || !slices.Contains(view.EffectiveGroups, "local.alpha.new") {
		t.Fatalf("a newly selected group left the ETag (%v)", view.EffectiveGroups)
	}
	if got := h.put(`{"requested":"local.beta"}`, tag); got.status != http.StatusPreconditionFailed {
		t.Fatalf("PUT with the tag of the old catalogue = %d, want 412", got.status)
	}
}

// reloadGroups writes the group file and reloads admission's catalogue.
func (h *harness) reloadGroups(names []string) {
	h.t.Helper()
	var doc strings.Builder
	doc.WriteString("groups:\n")
	for _, name := range names {
		fmt.Fprintf(&doc, "  - name: %s\n    moderated: false\n", name)
	}
	if err := os.WriteFile(filepath.Join(h.site, "groups.yaml"), []byte(doc.String()), 0o600); err != nil {
		h.t.Fatal(err)
	}
	reload, err := h.admission.PrepareGroupsReload()
	if err != nil {
		h.t.Fatal(err)
	}
	reload.Commit()
}

// A PUT reads its state in one section of the daemon's mutex and stores
// in a second. A change between the two decides the reply.
func TestAChangeBeforeTheStoreDecidesThePut(t *testing.T) {
	// The sections of a PUT: the login's lookup, the read, the store.
	const storeSection = 3
	for _, c := range []struct {
		name   string
		change func(t *testing.T, h *harness, d *fakeDaemon)
		want   int
	}{
		{"another save", func(t *testing.T, h *harness, d *fakeDaemon) {
			peer, _ := d.registry.Lookup("upstream")
			peer.Subscription.Requested = "local.gamma"
			peer.Subscription.Effective, _ = peers.CompileEffectiveSubscription("local.*", "local.gamma")
			d.registry, _ = d.registry.WithPeer(peer)
		}, http.StatusPreconditionFailed},
		{"the login removed", func(t *testing.T, h *harness, d *fakeDaemon) {
			peer, _ := d.registry.Lookup("upstream")
			peer.Inbound = nil
			d.registry, _ = d.registry.WithPeer(peer)
		}, http.StatusUnauthorized},
		{"the login rotated", func(t *testing.T, h *harness, d *fakeDaemon) {
			peer, _ := d.registry.Lookup("upstream")
			peer.Inbound.Verifier = otherVerifier
			d.registry, _ = d.registry.WithPeer(peer)
		}, http.StatusUnauthorized},
		{"management disabled", func(t *testing.T, h *harness, d *fakeDaemon) {
			d.web.Enabled = false
		}, http.StatusUnauthorized},
		{"the peers' app switched off", func(t *testing.T, h *harness, d *fakeDaemon) {
			d.web.Peers = false
		}, http.StatusUnauthorized},
		{"a newly selected group", func(t *testing.T, h *harness, d *fakeDaemon) {
			h.reloadGroups(append(slices.Clone(fixtureGroups), "local.alpha.new"))
		}, http.StatusPreconditionFailed},
		{"a group outside the subscription", func(t *testing.T, h *harness, d *fakeDaemon) {
			h.reloadGroups(append(slices.Clone(fixtureGroups), "other.new"))
		}, http.StatusOK},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			_, tag := h.get()
			h.daemon.set(func(d *fakeDaemon) {
				d.sections = 0
				d.onSection = func(section int, d *fakeDaemon) {
					if section == storeSection {
						c.change(t, h, d)
					}
				}
			})
			got := h.put(`{"requested":"local.beta"}`, tag)
			h.daemon.set(func(d *fakeDaemon) { d.onSection = nil })
			if got.status != c.want {
				t.Fatalf("PUT = %d, want %d: %s", got.status, c.want, got.body)
			}
			if c.want != http.StatusOK {
				if h.daemon.publications() != 0 {
					t.Fatal("a refused PUT published a registry")
				}
				if _, err := os.Stat(h.peerFile(management.PeerRequestedFile)); err == nil {
					t.Fatal("a refused PUT wrote the requested file")
				}
				return
			}
			// The reply is the representation in the live catalogue.
			saved, savedTag := decodeView(t, got)
			if _, freshTag := h.get(); freshTag != savedTag {
				t.Fatalf("PUT returned tag %q, GET %q", savedTag, freshTag)
			}
			if saved.Requested != "local.beta" {
				t.Fatalf("saved %+v", saved)
			}
		})
	}
}

// Two saves with the same tag: one wins, the other is told to reload.
func TestConcurrentSavesWithOneTagSaveOnce(t *testing.T) {
	h := newHarness(t)
	_, tag := h.get()
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	candidates := []string{"local.beta", "local.gamma"}
	replies := make(chan reply, len(candidates))
	errs := make(chan error, len(candidates))
	for _, candidate := range candidates {
		body := &heldBody{body: strings.NewReader(fmt.Sprintf(`{"requested":%q}`, candidate)), started: started, release: release}
		go func() {
			got, err := h.try(request{
				method: http.MethodPut, path: subscriptionPath("upstream"), name: feedLogin, secret: feedSecret,
				header: http.Header{"Content-Type": {"application/json"}, "If-Match": {tag}}, body: body,
			})
			if err != nil {
				errs <- err
				return
			}
			replies <- got
		}()
	}
	for range candidates {
		<-started
	}
	close(release)
	var saved []string
	conflicts := 0
	for range candidates {
		select {
		case err := <-errs:
			t.Fatal(err)
		case got := <-replies:
			switch got.status {
			case http.StatusOK:
				view, _ := decodeView(t, got)
				saved = append(saved, view.Requested)
			case http.StatusPreconditionFailed:
				conflicts++
			default:
				t.Fatalf("a concurrent save got %d: %s", got.status, got.body)
			}
		}
	}
	if len(saved) != 1 || conflicts != 1 {
		t.Fatalf("saved %v with %d conflicts; want one save and one conflict", saved, conflicts)
	}
	if view, _ := h.get(); view.Requested != saved[0] || h.daemon.publications() != 1 {
		t.Fatalf("GET = %+v after %d publications; want the one save %q", view, h.daemon.publications(), saved[0])
	}
}

// heldBody blocks its first read until release is closed, so both
// requests are past the login before either is read.
type heldBody struct {
	body    *strings.Reader
	started chan<- struct{}
	release <-chan struct{}
	once    sync.Once
}

func (b *heldBody) Read(p []byte) (int, error) {
	b.once.Do(func() {
		b.started <- struct{}{}
		<-b.release
	})
	return b.body.Read(p)
}

func TestAFailedStoreIsAServerErrorAndPublishesNothing(t *testing.T) {
	h := newHarness(t)
	// A directory where the requested file should be cannot be replaced.
	if err := os.Mkdir(h.peerFile(management.PeerRequestedFile), 0o700); err != nil {
		t.Fatal(err)
	}
	_, tag := h.get()
	got := h.put(`{"requested":"local.beta"}`, tag)
	if got.status != http.StatusInternalServerError || strings.Contains(got.body, h.site) {
		t.Fatalf("PUT = %d: %s; want 500 without the path", got.status, got.body)
	}
	if after, again := h.get(); again != tag || after.Requested != "local.alpha,local.alpha.*" || h.daemon.publications() != 0 {
		t.Fatalf("a failed store changed the subscription: %+v", after)
	}
}
