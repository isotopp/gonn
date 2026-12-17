package management

import (
	"bytes"
	"html/template"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"gonn/internal/readerapi"
	"gonn/internal/site"
	"gonn/web"
)

const (
	// Vite names an app's assets by their content, so they never change.
	cacheForever = "public, max-age=31536000, immutable"
	// The pages keep their names when their content changes.
	cacheRevalidate = "no-cache"
)

var startPage = template.Must(template.ParseFS(web.Start, "index.html"))

// newWebMux returns the routes of the web listener with the apps that cfg
// switches on. An app that is off has no routes, so each of its paths
// answers 404.
func (s *Service) newWebMux(cfg site.WebSettings) (*http.ServeMux, error) {
	var start bytes.Buffer
	if err := startPage.Execute(&start, cfg); err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", s.serveAuthenticatedMetrics)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		servePage(w, r, "index.html", start.Bytes(), cacheRevalidate)
	})
	mux.HandleFunc("GET /start.css", func(w http.ResponseWriter, r *http.Request) {
		serveFile(w, r, web.Start, "start.css", cacheRevalidate)
	})
	if cfg.Peers {
		registerApp(mux, "/peers/", s.peersApp)
		mux.HandleFunc(subscriptionRoute, s.servePeerSubscription)
	}
	if cfg.Readers {
		registerApp(mux, "/readers/", s.readersApp)
		if s.readerAPI != nil {
			mux.Handle(readerapi.Prefix, s.readerAPI)
		}
	}
	return mux, nil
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

// servePage writes a page or a file of one, with the headers that keep a
// browser from loading or running anything from elsewhere.
func servePage(w http.ResponseWriter, r *http.Request, name string, body []byte, cacheControl string) {
	w.Header().Set("Cache-Control", cacheControl)
	w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, path.Base(name), time.Time{}, bytes.NewReader(body))
}
