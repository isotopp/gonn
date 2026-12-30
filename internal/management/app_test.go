package management_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"gonn/internal/management"
	"gonn/internal/site"
	"gonn/web"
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
	h.reload(true, true)
	if err := os.WriteFile(filepath.Join(h.site, "token"), []byte("fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.daemon.set(func(d *fakeDaemon) { d.tokenFile = "token" })
	assets := map[string][]string{}
	for _, app := range []string{"/peers/", "/readers/"} {
		for _, link := range linksOf(h.do(request{path: app + "v1/"}).body) {
			if strings.HasPrefix(link, app+"v1/assets/") {
				assets[app] = append(assets[app], link)
			}
		}
		if len(assets[app]) == 0 {
			t.Fatalf("%s links to no assets of its own", app)
		}
	}

	for _, on := range []struct{ peers, readers bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
		t.Run(fmt.Sprintf("peers=%t,readers=%t", on.peers, on.readers), func(t *testing.T) {
			h.t = t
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
			}{{"/peers/", on.peers}, {"/readers/", on.readers}} {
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
		peers, readers bool
		want           []string // the links of the first part
	}{
		{false, false, nil},
		{true, false, []string{"/peers/"}},
		{false, true, []string{"/readers/"}},
		{true, true, []string{"/readers/", "/peers/"}},
	} {
		t.Run(fmt.Sprintf("peers=%t,readers=%t", c.peers, c.readers), func(t *testing.T) {
			h.t = t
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
	h := newHarness(t, func(o *management.Options) { o.PeersApp, o.ReadersApp = app, app })
	served := map[string]string{
		"v1/": "page one", "v1/assets/app.js": "script one",
		"v2/": "page two", "v2/assets/app.js": "script two",
	}
	h.reload(true, true)
	for _, prefix := range []string{"/peers/", "/readers/"} {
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

	h.reload(false, false)
	for _, prefix := range []string{"/peers/", "/readers/"} {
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
