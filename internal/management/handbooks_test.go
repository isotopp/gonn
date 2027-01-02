package management_test

import (
	"net/http"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/isotopp/gonn/internal/handbooks"
	"github.com/isotopp/gonn/internal/management"
	"github.com/isotopp/gonn/internal/site"
)

// The handbooks are there whatever the switches of the apps say.
func TestHandbooksAreServed(t *testing.T) {
	h := newHarness(t)
	h.reload(false, false)
	const page = "text/html; charset=utf-8"
	for path, want := range map[string]struct{ contentType, text string }{
		"/handbooks/":                        {page, "For people who cook."},
		"/handbooks/cooking/":                {page, "Start"},
		"/handbooks/cooking/soups/01-leek":   {page, "Leek soup"},
		"/handbooks/cooking/tools/":          {page, "oven.conf"},
		"/handbooks/cooking/tools/oven.conf": {"text/plain; charset=utf-8", "heat <high>\n"},
		"/handbooks/cooking/soups/pot.svg":   {"image/svg+xml", "<svg/>"},
	} {
		got := h.do(request{path: path})
		if got.status != http.StatusOK || got.header.Get("Content-Type") != want.contentType || !strings.Contains(got.body, want.text) {
			t.Errorf("GET %s = %d, %s, without %q:\n%s", path, got.status, got.header.Get("Content-Type"), want.text, got.body)
		}
	}
	for _, path := range []string{"/handbooks", "/handbooks/cooking", "/handbooks/cooking/tools"} {
		got := h.do(request{path: path})
		if target := got.header.Get("Location"); got.status != http.StatusTemporaryRedirect || target != path+"/" {
			t.Errorf("GET %s = %d to %q, want %s/", path, got.status, target, path)
		}
		if cache := got.header.Get("Cache-Control"); cache != "no-cache" {
			t.Errorf("the redirect of %s has Cache-Control %q", path, cache)
		}
	}
}

func TestOtherHandbookPathsAreNotFound(t *testing.T) {
	h := newHarness(t)
	for _, path := range []string{
		"/handbooks/baking/", "/handbooks/baking", "/handbooks/cooking/missing", "/handbooks/cooking/README.md",
		"/handbooks/cooking/soups/01-leek.md", "/handbooks/cooking/soups/01-leek/", "/handbooks/cooking/tools/oven.conf/",
		"/handbooks/../metrics", "/handbooks/cooking/..", "/handbooks/cooking/../cooking/", "/handbooks/cooking/soups/../../../site.yaml",
		"/handbooks/%2e%2e/site.yaml", "/handbooks/cooking/%2E%2E/cooking/", "/handbooks/..%2Fsite.yaml",
		"/handbooks%2Fcooking/", "/handbooks/cooking%2F", "/handbooks/cooking%2ftools/", "/handbooks/cooking/tools%2Foven.conf",
		"/handbooks/cooking/tools%5Coven.conf", "/handbooks/cooking/%00",
	} {
		if got := h.do(request{path: path}); got.status != http.StatusNotFound {
			t.Errorf("GET %s = %d to %q, want 404", path, got.status, got.header.Get("Location"))
		}
	}
}

// Nobody is asked who they are, and nothing depends on it.
func TestHandbooksAreTheSameForEverybody(t *testing.T) {
	h := newHarness(t)
	h.reload(true, true)
	for _, path := range []string{"/handbooks", "/handbooks/", "/handbooks/cooking/soups/01-leek", "/handbooks/baking/"} {
		stranger := h.do(request{path: path})
		known := h.do(request{path: path, name: operatorLogin, secret: operatorSecret, header: http.Header{"Cookie": {"gonn_session=abc"}}})
		if stranger.text() != known.text() {
			t.Errorf("%s differs with a login:\n%s\n%s", path, stranger.text(), known.text())
		}
		if cookie := stranger.header.Get("Set-Cookie"); cookie != "" {
			t.Errorf("%s sets the cookie %s", path, cookie)
		}
	}
}

// Browsers ask again at each visit. The answer is short if nothing changed.
func TestUnchangedPagesAreNotSentAgain(t *testing.T) {
	h := newHarness(t)
	for _, path := range []string{"/", "/style.css", "/handbooks/cooking/"} {
		first := h.do(request{path: path})
		tag := first.header.Get("ETag")
		if tag != strongTag(first.body) {
			t.Errorf("%s has the ETag %s, want %s", path, tag, strongTag(first.body))
		}
		again := h.do(request{path: path, header: http.Header{"If-None-Match": {tag}}})
		if again.status != http.StatusNotModified || again.body != "" {
			t.Errorf("%s = %d with %d bytes the second time", path, again.status, len(again.body))
		}
	}
}

// A handbook with a mistake keeps the listener from opening, and the error
// names the mistake.
func TestBrokenHandbookIsAnError(t *testing.T) {
	broken := handbooks.Handbook{Name: "broken", Title: "Broken", Source: "manuals/broken",
		Files: fstest.MapFS{"README.md": {Data: []byte("# Start\n\n[gone](missing.md)")}}}
	service := management.New(management.Options{Handbooks: []handbooks.Handbook{broken}})
	defer service.Close()
	_, err := service.PrepareHTTPS(site.WebSettings{Enabled: true, Address: "127.0.0.1:0"})
	if err == nil || !strings.Contains(err.Error(), "manuals/broken/README.md:3") {
		t.Errorf("got error %v", err)
	}
}

// The welcome page offers each handbook by itself, and says whom it is for.
func TestWelcomePageOffersEveryHandbook(t *testing.T) {
	garden := handbooks.Handbook{Name: "garden", Title: "Garden & yard", Readers: "For people who dig.", Source: "manuals/garden",
		Files: fstest.MapFS{"README.md": {Data: []byte("# Garden")}}}
	h := newHarness(t, func(o *management.Options) { o.Handbooks = append(o.Handbooks, garden) })
	page := h.do(request{path: "/"}).body
	for _, want := range []string{
		`<a href="/handbooks/cooking/">Cookery book</a>`, "For people who cook.",
		`<a href="/handbooks/garden/">Garden &amp; yard</a>`, "For people who dig.",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the welcome page lacks %s:\n%s", want, page)
		}
	}
}
