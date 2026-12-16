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
// open listener. The start page links to what is on.
func TestEachAppIsServedWhileItIsSwitchedOn(t *testing.T) {
	h := newHarness(t)
	h.reload(true, true)
	if err := os.WriteFile(filepath.Join(h.site, "token"), []byte("fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.daemon.set(func(d *fakeDaemon) { d.tokenFile = "token" })
	assets := map[string][]string{}
	for _, app := range []string{"/peers/", "/readers/"} {
		for _, link := range linksOf(h.do(request{path: app}).body) {
			if strings.HasPrefix(link, app+"assets/") {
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
				status(app.path, page)
				for _, asset := range assets[app.path] {
					status(asset, page)
				}
				if got := status(strings.TrimSuffix(app.path, "/"), redirect); app.on && got.header.Get("Location") != app.path {
					t.Errorf("%s without its slash leads to %q", app.path, got.header.Get("Location"))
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
			if !slices.Equal(links, offered) {
				t.Errorf("the start page offers %v, want %v", links, offered)
			}

			// The metrics do not depend on the apps.
			status("/metrics", http.StatusUnauthorized)
			// The paths before the apps had prefixes, and an app's files
			// under the other prefix.
			status("/api/v1/peers/upstream/subscription", http.StatusNotFound)
			status(strings.TrimPrefix(assets["/peers/"][0], "/peers"), http.StatusNotFound)
			status("/readers"+strings.TrimPrefix(assets["/peers/"][0], "/peers"), http.StatusNotFound)
			status("/peers/assets/missing.js", http.StatusNotFound)
			status("/peers/assets/..%2Findex.html", http.StatusNotFound)
		})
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
		{"/", "gonn", "/start.css", "no-cache"},
		{"/peers/", "Peer subscriptions", "/peers/assets/", "public, max-age=31536000, immutable"},
		{"/readers/", "Newsreader", "/readers/assets/", "public, max-age=31536000, immutable"},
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
			case !strings.HasPrefix(link, "/") || strings.HasPrefix(link, "//"):
				t.Errorf("%s refers to %s, outside the listener", c.page, link)
			}
		}
		if loaded == 0 {
			t.Errorf("%s loads no files of its own", c.page)
		}
	}
}
