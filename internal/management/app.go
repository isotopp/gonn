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
		registerApp(mux, "/peers/", web.Peers)
		mux.HandleFunc(subscriptionRoute, s.servePeerSubscription)
	}
	if cfg.Readers {
		registerApp(mux, "/readers/", web.Readers)
		if s.readerAPI != nil {
			mux.Handle(readerapi.Prefix, s.readerAPI)
		}
	}
	return mux, nil
}

// registerApp serves a built app under prefix, which begins and ends with
// a slash: its page at prefix, and its assets below prefix and assets/. The
// prefix without its last slash leads to the page. The redirect is a
// temporary one, so that a browser does not remember it when the app is
// switched off.
func registerApp(mux *http.ServeMux, prefix string, app fs.FS) {
	mux.Handle("GET "+strings.TrimSuffix(prefix, "/"), http.RedirectHandler(prefix, http.StatusTemporaryRedirect))
	mux.HandleFunc("GET "+prefix+"{$}", func(w http.ResponseWriter, r *http.Request) {
		serveFile(w, r, app, "index.html", cacheRevalidate)
	})
	mux.HandleFunc("GET "+prefix+"assets/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if strings.ContainsAny(name, "/\\") || name == "." || name == ".." {
			http.NotFound(w, r)
			return
		}
		serveFile(w, r, app, "assets/"+name, cacheForever)
	})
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
