package management_test

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/isotopp/gonn/internal/management"
	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/web"
)

var (
	pageLinks = regexp.MustCompile(`(?:href|src|action)="([^"]*)"`)
	// inlineCode finds what the content security policy would block: a
	// script without a source, a style element, a style or event attribute.
	inlineCode = regexp.MustCompile(`(?i)<script(?:\s+(?:type|crossorigin)(?:="[^"]*")?)*\s*>|<style|\sstyle=|\son[a-z]+=`)
)

// linksOf are the addresses a page refers to.
func linksOf(page string) []string {
	var links []string
	for _, match := range pageLinks.FindAllStringSubmatch(page, -1) {
		links = append(links, match[1])
	}
	return links
}

// Each switch turns its app on and off, page, assets and interface, on the
// open listener. The welcome page links to what is on.
func TestEachAppIsServedWhileItIsSwitchedOn(t *testing.T) {
	h := newHarness(t)
	h.adminApp = true
	h.reload(true, true)
	if err := os.WriteFile(filepath.Join(h.site, "token"), []byte("fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.setTokenFile("token")
	assets := map[string][]string{}
	for _, app := range []string{"/peers/", "/readers/", "/admin/"} {
		for _, link := range linksOf(h.do(request{path: app + "v1/"}).body) {
			if strings.HasPrefix(link, app+"v1/assets/") {
				assets[app] = append(assets[app], link)
			}
		}
		if len(assets[app]) == 0 {
			t.Fatalf("%s links to no assets of its own", app)
		}
	}

	for _, on := range []struct{ peers, readers, admin bool }{
		{false, false, false}, {true, false, false}, {false, true, false}, {false, false, true}, {true, true, true},
	} {
		t.Run(fmt.Sprintf("peers=%t,readers=%t,admin=%t", on.peers, on.readers, on.admin), func(t *testing.T) {
			h.t = t
			h.adminApp = on.admin
			h.reload(on.peers, on.readers)
			status := func(path string, want int) reply {
				t.Helper()
				got := h.do(request{path: path})
				if got.status != want {
					t.Errorf("GET %s = %d, want %d", path, got.status, want)
				}
				return got
			}
			var offered []string
			for _, app := range []struct {
				path string
				on   bool
			}{{"/peers/", on.peers}, {"/readers/", on.readers}, {"/admin/", on.admin}} {
				page, redirect := http.StatusNotFound, http.StatusNotFound
				if app.on {
					offered = append(offered, app.path)
					page, redirect = http.StatusOK, http.StatusTemporaryRedirect
				}
				status(app.path+"v1/", page)
				for _, asset := range assets[app.path] {
					status(asset, page)
				}
				for _, path := range []string{app.path, strings.TrimSuffix(app.path, "/"), app.path + "v1"} {
					got := status(path, redirect)
					if !app.on {
						continue
					}
					if target := got.header.Get("Location"); target != app.path+"v1/" {
						t.Errorf("%s leads to %q", path, target)
					}
					if cache := got.header.Get("Cache-Control"); cache != "no-cache" {
						t.Errorf("the redirect of %s has Cache-Control %q", path, cache)
					}
				}
			}
			api := http.StatusNotFound
			if on.peers {
				api = http.StatusUnauthorized
			}
			status(subscriptionPath("upstream"), api)
			// Without the build of the app, the interface refuses the request.
			api = http.StatusNotFound
			if on.admin {
				api = http.StatusConflict
			}
			status("/admin/api/session", api)

			var links []string
			for _, link := range linksOf(status("/", http.StatusOK).body) {
				if strings.HasSuffix(link, "/") {
					links = append(links, link)
				}
			}
			slices.Sort(links)
			offered = append(offered, "/", "/handbooks/cooking/") // always
			slices.Sort(offered)
			if !slices.Equal(links, offered) {
				t.Errorf("the welcome page offers %v, want %v", links, offered)
			}

			// The metrics do not depend on the apps.
			status("/metrics", http.StatusUnauthorized)
			// The paths before the apps had prefixes, those before they had
			// versions, and an app's files under the other prefix.
			status("/api/v1/peers/upstream/subscription", http.StatusNotFound)
			file := strings.TrimPrefix(assets["/peers/"][0], "/peers/v1/")
			status("/"+file, http.StatusNotFound)
			status("/peers/"+file, http.StatusNotFound)
			status("/readers/v1/"+file, http.StatusNotFound)
			status("/peers/v2/", http.StatusNotFound)
			status("/peers/v1/assets/missing.js", http.StatusNotFound)
			status("/peers/v1/assets/..%2Findex.html", http.StatusNotFound)
		})
	}
}

// The welcome page has the interfaces that are on in one part and the
// handbooks in another, each with a heading. Without interfaces there is only
// the second.
func TestTheWelcomePageKeepsInterfacesAndDocumentationApart(t *testing.T) {
	const interfaces, documentation = "Web interfaces", "Documentation"
	section := regexp.MustCompile(`(?s)<section class="[a-z]+" aria-labelledby="([a-z]+)">\s*<h2 id="([a-z]+)">([^<]+)</h2>(.*?)</section>`)
	h := newHarness(t)
	for _, c := range []struct {
		peers, readers, admin bool
		want                  []string // the links of the first part
	}{
		{false, false, false, nil},
		{true, false, false, []string{"/peers/"}},
		{false, true, false, []string{"/readers/"}},
		{true, true, false, []string{"/readers/", "/peers/"}},
		{false, false, true, []string{"/admin/"}},
		{true, false, true, []string{"/peers/", "/admin/"}},
		{false, true, true, []string{"/readers/", "/admin/"}},
		{true, true, true, []string{"/readers/", "/peers/", "/admin/"}},
	} {
		t.Run(fmt.Sprintf("peers=%t,readers=%t,admin=%t", c.peers, c.readers, c.admin), func(t *testing.T) {
			h.t = t
			h.adminApp = c.admin
			h.reload(c.peers, c.readers)
			page := h.do(request{path: "/"}).body
			var headings []string
			links := map[string][]string{}
			for _, part := range section.FindAllStringSubmatch(page, -1) {
				if part[1] != part[2] {
					t.Errorf("the part %q is labelled by %q, not by its heading %q", part[3], part[1], part[2])
				}
				headings = append(headings, part[3])
				links[part[3]] = linksOf(part[4])
			}
			want := []string{documentation}
			if c.want != nil {
				want = []string{interfaces, documentation}
			}
			if !slices.Equal(headings, want) || strings.Count(page, "<section") != len(want) || strings.Count(page, "<h2") != len(want) {
				t.Fatalf("the page has the parts %q, want %q:\n%s", headings, want, page)
			}
			if !slices.Equal(links[interfaces], c.want) {
				t.Errorf("the interfaces are %q, want %q", links[interfaces], c.want)
			}
			if got := links[documentation]; !slices.Equal(got, []string{"/handbooks/cooking/"}) {
				t.Errorf("the documentation is %q", got)
			}
		})
	}
}

// An old version of an app works beside the new one. The path without a
// version leads to the current one, which need not be the newest.
// The welcome page shows the version only while web.show-version is on, and
// follows it on the open listener.
func TestTheWelcomePageShowsTheVersionIfAsked(t *testing.T) {
	h := newHarness(t, func(o *management.Options) { o.Version = "v1.2.3<dev>" })
	const shown = "<p>gonn v1.2.3&lt;dev&gt;</p>"
	for _, show := range []bool{false, true, false} {
		change, err := h.service.PrepareHTTPS(site.WebSettings{Enabled: true, Address: "127.0.0.1:0", ShowVersion: show})
		if err != nil {
			t.Fatal(err)
		}
		h.daemon.set(func(*fakeDaemon) { change.Commit() })
		if page := h.do(request{path: "/"}); strings.Contains(string(page.body), shown) != show || !show && strings.Contains(string(page.body), "1.2.3") {
			t.Errorf("web.show-version %v:\n%s", show, page.body)
		}
	}
}

func TestAllVersionsOfAnAppAreServed(t *testing.T) {
	version := func(name string) fstest.MapFS {
		return fstest.MapFS{
			"index.html":    {Data: []byte("page " + name)},
			"assets/app.js": {Data: []byte("script " + name)},
		}
	}
	app := web.App{Current: "v1", Versions: []web.Version{{Name: "v1", Files: version("one")}, {Name: "v2", Files: version("two")}}}
	h := newHarness(t, func(o *management.Options) { o.PeersApp, o.ReadersApp, o.AdminApp = app, app, app })
	served := map[string]string{
		"v1/": "page one", "v1/assets/app.js": "script one",
		"v2/": "page two", "v2/assets/app.js": "script two",
	}
	h.adminApp = true
	h.reload(true, true)
	for _, prefix := range []string{"/peers/", "/readers/", "/admin/"} {
		for path, want := range served {
			if got := h.do(request{path: prefix + path}); got.status != http.StatusOK || got.body != want {
				t.Errorf("GET %s%s = %d %q, want %q", prefix, path, got.status, got.body, want)
			}
		}
		for path, want := range map[string]string{"": "v1/", "v1": "v1/", "v2": "v2/"} {
			got := h.do(request{path: prefix + path})
			if target := got.header.Get("Location"); got.status != http.StatusTemporaryRedirect || target != prefix+want {
				t.Errorf("GET %s%s = %d to %q, want %s%s", prefix, path, got.status, target, prefix, want)
			}
		}
	}

	h.adminApp = false
	h.reload(false, false)
	for _, prefix := range []string{"/peers/", "/readers/", "/admin/"} {
		for _, path := range []string{"", "v1", "v1/", "v1/assets/app.js", "v2", "v2/", "v2/assets/app.js"} {
			if got := h.do(request{path: prefix + path}); got.status != http.StatusNotFound {
				t.Errorf("GET %s%s = %d while the app is off", prefix, path, got.status)
			}
		}
	}
}

// Every page and every file it loads has the strict headers, comes from the
// listener itself, and has no inline scripts or styles.
func TestPagesLoadOnlyTheirOwnFilesUnderAStrictPolicy(t *testing.T) {
	h := newHarness(t)
	h.adminApp = true
	h.reload(true, true)
	const policy = "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'"
	get := func(path, cache string) reply {
		t.Helper()
		got := h.do(request{path: path})
		if got.status != http.StatusOK || got.body == "" {
			t.Fatalf("GET %s = %d with %d bytes", path, got.status, len(got.body))
		}
		for name, want := range map[string]string{
			"Content-Security-Policy": policy, "X-Content-Type-Options": "nosniff", "Cache-Control": cache,
			"Referrer-Policy": "same-origin",
		} {
			if value := got.header.Get(name); value != want {
				t.Errorf("GET %s has %s %q, want %q", path, name, value, want)
			}
		}
		return got
	}
	for _, c := range []struct{ page, text, files, cache string }{
		{"/", "gonn", "/style.css", "no-cache"},
		{"/handbooks/", "For people who cook.", "/style.css", "no-cache"},
		{"/handbooks/cooking/", "Start", "/style.css", "no-cache"},
		{"/handbooks/cooking/soups/01-leek", "Leek soup", "/handbooks/cooking/soups/pot.svg", "no-cache"},
		{"/peers/v1/", "Peer subscriptions", "/peers/v1/assets/", "public, max-age=31536000, immutable"},
		{"/readers/v1/", "Newsreader", "/readers/v1/assets/", "public, max-age=31536000, immutable"},
		{"/admin/v1/", "Administration", "/admin/v1/assets/", "public, max-age=31536000, immutable"},
	} {
		page := get(c.page, "no-cache")
		if contentType := page.header.Get("Content-Type"); contentType != "text/html; charset=utf-8" {
			t.Errorf("%s has type %q", c.page, contentType)
		}
		if !strings.Contains(page.body, c.text) {
			t.Errorf("%s does not say %q", c.page, c.text)
		}
		if found := inlineCode.FindString(page.body); found != "" {
			t.Errorf("%s has inline code: %s", c.page, found)
		}
		loaded := 0
		for _, link := range linksOf(page.body) {
			switch {
			case strings.HasPrefix(link, c.files):
				get(link, c.cache)
				loaded++
			case strings.HasPrefix(link, "#"):
			case !strings.HasPrefix(link, "/") || strings.HasPrefix(link, "//"):
				t.Errorf("%s refers to %s, outside the listener", c.page, link)
			}
		}
		if loaded == 0 {
			t.Errorf("%s loads no files of its own", c.page)
		}
	}
}

// The interface takes the build that the page can read from its own script, and no
// other. The interface goes with its switch, and with the whole listener.
func TestTheAdminInterfaceTakesTheBuildOfItsPage(t *testing.T) {
	h := newHarness(t)
	h.adminApp = true
	h.reload(false, false)
	build := web.Admin.Versions[0].Build()
	if build == "" || !strings.Contains(h.do(request{path: "/admin/v1/"}).body, "/assets/"+build+".js") {
		t.Fatalf("the build %q is not that of the page", build)
	}
	ask := func(build string) reply {
		return h.do(request{path: "/admin/api/session", header: http.Header{"Gonn-Build": {build}}})
	}
	if got := ask(build); got.status != http.StatusUnauthorized || !strings.Contains(got.body, "no_accounts") {
		t.Errorf("the present build: %d %s", got.status, got.body)
	}
	if got := ask("other"); got.status != http.StatusConflict || !strings.Contains(got.body, "reload") {
		t.Errorf("another build: %d %s", got.status, got.body)
	}
	h.adminApp = false
	h.reload(false, false)
	if got := ask(build); got.status != http.StatusNotFound {
		t.Errorf("switched off: %d %s", got.status, got.body)
	}
}

// Whatever the listener sends without a page around it is no page and no script for a
// browser, since the admin app has the same origin.
func TestNoAnswerIsTakenForAPage(t *testing.T) {
	h := newHarness(t)
	h.adminApp = true
	h.reload(true, true)
	if err := os.WriteFile(filepath.Join(h.site, "token"), []byte("fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.setTokenFile("token")
	for _, c := range []struct {
		req         request
		status      int
		contentType string
	}{
		{request{path: subscriptionPath("upstream"), name: operatorLogin, secret: operatorSecret}, 200, "application/json"},
		{request{path: subscriptionPath("upstream")}, 401, "text/plain; charset=utf-8"},
		// Its 200 needs the real counters, and is in the daemon test.
		{request{path: "/metrics"}, 401, "text/plain; charset=utf-8"},
		{request{path: "/<script>"}, 404, "text/plain; charset=utf-8"},
		{request{path: "/admin/api/<script>"}, 409, "application/json"},
	} {
		got := h.do(c.req)
		if got.status != c.status || got.header.Get("Content-Type") != c.contentType || got.header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("GET %s: %s", c.req.path, got.text())
		}
	}
}

// Whatever a JSON interface answers, also an error, no browser keeps it, runs or loads
// anything in it, or puts it on a page of another site.
func TestEveryAnswerOfAnInterfaceHasTheStrictHeaders(t *testing.T) {
	h := newHarness(t)
	h.adminApp = true
	h.reload(true, true)
	own := request{path: subscriptionPath("upstream"), name: operatorLogin, secret: operatorSecret}
	with := func(change func(*request)) request { changed := own; change(&changed); return changed }
	for _, c := range []struct {
		name   string
		req    request
		status int
	}{
		{"a subscription", own, 200},
		{"no login", request{path: own.path}, 401},
		{"another peer", with(func(r *request) { r.path = subscriptionPath("down") }), 403},
		{"no such peer", with(func(r *request) { r.path = subscriptionPath("a%20b") }), 404},
		{"no such call", with(func(r *request) { r.path = "/peers/api/v1/upstream/nothing" }), 404},
		{"no such version", request{path: "/peers/api/v0/"}, 404},
		{"dots in the path", request{path: "/peers/api/v1/%2e%2e/subscription"}, 404},
		{"no such method", with(func(r *request) { r.method = "DELETE" }), 405},
		{"no tag", with(func(r *request) { r.method = "PUT" }), 428},
		{"another tag", with(func(r *request) { r.method = "PUT"; r.header = http.Header{"If-Match": {`"x"`}} }), 412},
		{"no such period", with(func(r *request) { r.path = statisticsPath("upstream") + "?period=x" }), 400},
		{"no call of admins", request{path: "/admin/api/nothing"}, 409},
	} {
		got := h.do(c.req)
		if got.status != c.status {
			t.Errorf("%s: %d, want %d", c.name, got.status, c.status)
		}
		strictHeaders(t, c.name, got.header)
	}
}

func strictHeaders(t *testing.T, name string, header http.Header) {
	t.Helper()
	for field, want := range map[string]string{
		"Cache-Control":                "no-store",
		"X-Content-Type-Options":       "nosniff",
		"Content-Security-Policy":      "default-src 'none'; frame-ancestors 'none'",
		"Cross-Origin-Resource-Policy": "same-origin",
	} {
		if values := header.Values(field); len(values) != 1 || values[0] != want {
			t.Errorf("%s: %s = %q, want %q", name, field, values, want)
		}
	}
}

// The web service can move to another address that has its port too, as from loopback
// to all addresses, which Linux refuses while the old listener is there. Until the
// change is committed, and if it never is, the old one serves.
func TestTheWebServiceMovesOnItsPort(t *testing.T) {
	h := newHarness(t)
	first := h.service.Address()
	_, port, _ := net.SplitHostPort(first)
	next := net.JoinHostPort("localhost", port) // Not all addresses, for which macOS may ask the user.
	if runtime.GOOS == "linux" {
		next = net.JoinHostPort("0.0.0.0", port)
	}
	for _, step := range []struct {
		address string
		commit  bool
	}{{next, false}, {next, true}, {first, true}} {
		change, err := h.service.PrepareHTTPS(site.WebSettings{Enabled: true, Address: step.address})
		if err != nil {
			t.Fatal(err)
		}
		if step.commit {
			h.daemon.set(func(*fakeDaemon) { change.Commit() })
		} else {
			change.Discard()
		}
		if got := h.do(request{path: "/"}); got.status != http.StatusOK {
			t.Errorf("%+v: %d", step, got.status)
		}
	}
}
