package management

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/adminapi"
	"github.com/isotopp/gonn/internal/handbooks"
	"github.com/isotopp/gonn/internal/readerapi"
	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/web"
)

const (
	// Vite names an app's assets by their content, so they never change.
	cacheForever = "public, max-age=31536000, immutable"
	// The pages keep their names when their content changes.
	cacheRevalidate = "no-cache"
)

// stylesheet is the address of the one stylesheet of the welcome page and the
// handbooks. It is not below /handbooks/, so that a proxy can refuse that.
const stylesheet = "/style.css"

// welcome is what the page at / offers.
type welcome struct {
	// Interfaces are those that are on. The page has no part for them if
	// there are none.
	Interfaces []webInterface
	Handbooks  []handbooks.Handbook
	// Version is empty if the page does not show it.
	Version string
}

// webInterface is an entry of the welcome page: where it leads, whom it is
// for, and which login it wants.
type webInterface struct{ URL, Title, Readers, Login string }

// webInterfaces are the interfaces that cfg switches on, in the order of the
// welcome page.
func webInterfaces(cfg site.WebSettings) []webInterface {
	var on []webInterface
	for _, each := range []struct {
		on bool
		webInterface
	}{
		{cfg.Readers, webInterface{"/readers/", "Read news",
			"For people with a reader account here.", "You log in with it."}},
		{cfg.Peers, webInterface{"/peers/", "Manage your news feed",
			"For peers of this site, who choose the groups they get.", "You log in with your peer login."}},
		{cfg.Admin, webInterface{"/admin/", "Administer this site",
			"For the people who run this site.", "You log in with an admin account."}},
	} {
		if each.on {
			on = append(on, each.webInterface)
		}
	}
	return on
}

var startPage = template.Must(template.ParseFS(web.Start, "index.html"))

// newWebMux returns the routes of the web listener with the apps that cfg
// switches on, and the handbooks, which have no switch. An app that is off has
// no routes, so each of its paths answers 404.
func (s *Service) newWebMux(cfg site.WebSettings) (*http.ServeMux, error) {
	var start bytes.Buffer
	page := welcome{Interfaces: webInterfaces(cfg), Handbooks: s.handbooks}
	if cfg.ShowVersion {
		page.Version = s.version
	}
	if err := startPage.Execute(&start, page); err != nil {
		return nil, err
	}
	pages, err := s.handbookPages()
	if err != nil {
		return nil, fmt.Errorf("handbooks: %w", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", s.serveAuthenticatedMetrics)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		servePage(w, r, "index.html", start.Bytes(), cacheRevalidate)
	})
	mux.HandleFunc("GET "+stylesheet, func(w http.ResponseWriter, r *http.Request) {
		serveFile(w, r, web.Start, "style.css", cacheRevalidate)
	})
	mux.Handle("GET /handbooks", serveHandbooks(pages))
	mux.Handle("GET /handbooks/", serveHandbooks(pages))
	if cfg.Peers {
		registerApp(mux, "/peers/", s.peersApp)
		s.registerPeersCalls(mux)
	}
	if cfg.Readers {
		registerApp(mux, "/readers/", s.readersApp)
		if s.readerAPI != nil {
			mux.Handle(readerapi.Prefix, s.readerAPI)
		}
	}
	if cfg.Admin {
		registerApp(mux, "/admin/", s.adminApp)
		if s.adminAPI != nil {
			mux.Handle(adminapi.Prefix, s.adminAPI)
		}
	}
	return mux, nil
}

// serveHandbooks serves the pages and files of the handbooks by path. A
// directory without its slash leads to the one with it. Nothing else can be
// reached, since no path is looked up on a disk.
func serveHandbooks(pages map[string]handbooks.File) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if strings.Contains(strings.ToLower(r.URL.EscapedPath()), "%2f") {
			// A second address for the same page, on which its links would
			// not work.
			http.NotFound(w, r)
			return
		}
		if file, found := pages[path]; found {
			w.Header().Set("Content-Type", file.ContentType)
			servePage(w, r, path, file.Body, cacheRevalidate)
			return
		}
		if _, found := pages[path+"/"]; found {
			redirectTo((&url.URL{Path: path + "/"}).String())(w, r)
			return
		}
		http.NotFound(w, r)
	}
}

// registerApp serves all versions of an app under prefix, which begins and
// ends with a slash, each below its name. The prefix leads to the current
// version.
func registerApp(mux *http.ServeMux, prefix string, app web.App) {
	current := redirectTo(prefix + app.Current + "/")
	mux.Handle("GET "+strings.TrimSuffix(prefix, "/"), current)
	mux.Handle("GET "+prefix+"{$}", current)
	for _, version := range app.Versions {
		registerVersion(mux, prefix+version.Name+"/", version.Files)
	}
}

// registerVersion serves one build of an app: its page at prefix, and its
// assets below prefix and assets/. The prefix without its last slash leads
// to the page.
func registerVersion(mux *http.ServeMux, prefix string, files fs.FS) {
	mux.Handle("GET "+strings.TrimSuffix(prefix, "/"), redirectTo(prefix))
	mux.HandleFunc("GET "+prefix+"{$}", func(w http.ResponseWriter, r *http.Request) {
		serveFile(w, r, files, "index.html", cacheRevalidate)
	})
	mux.HandleFunc("GET "+prefix+"assets/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if strings.ContainsAny(name, "/\\") || name == "." || name == ".." {
			http.NotFound(w, r)
			return
		}
		serveFile(w, r, files, "assets/"+name, cacheForever)
	})
}

// redirectTo leads to target for now: a browser must ask again at each
// visit, since the current version can change and an app can be switched off.
func redirectTo(target string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", cacheRevalidate)
		http.Redirect(w, r, target, http.StatusTemporaryRedirect)
	}
}

func serveFile(w http.ResponseWriter, r *http.Request, files fs.FS, name, cacheControl string) {
	body, err := fs.ReadFile(files, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	servePage(w, r, name, body, cacheControl)
}

// entityTag is a strong ETag: the digest of the body.
func entityTag(body []byte) string { return fmt.Sprintf("\"%x\"", sha256.Sum256(body)) }

// servePage writes a page or a file of one, with the headers that keep a
// browser from loading or running anything from elsewhere. A browser that has
// the same body already gets 304. The type comes from the name, unless the
// caller has set one.
func servePage(w http.ResponseWriter, r *http.Request, name string, body []byte, cacheControl string) {
	w.Header().Set("Cache-Control", cacheControl)
	w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Other sites do not learn which page a link was on. Not no-referrer, with which
	// browsers can send "Origin: null" to gonn itself, and it refuses that.
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("ETag", entityTag(body))
	http.ServeContent(w, r, path.Base(name), time.Time{}, bytes.NewReader(body))
}
