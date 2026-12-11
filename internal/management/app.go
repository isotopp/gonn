package management

import (
	"bytes"
	"net/http"
	"path"
	"strings"
	"time"

	"gonn/web"
)

// subscriptionApp is the built peer subscription app.
var subscriptionApp = web.Dist

func registerSubscriptionApp(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		serveSubscriptionAsset(w, r, "index.html", "no-cache")
	})
	mux.HandleFunc("GET /assets/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if strings.ContainsAny(name, "/\\") || name == "." || name == ".." {
			http.NotFound(w, r)
			return
		}
		serveSubscriptionAsset(w, r, "assets/"+name, "public, max-age=31536000, immutable")
	})
}

func serveSubscriptionAsset(w http.ResponseWriter, r *http.Request, name, cacheControl string) {
	body, err := subscriptionApp.ReadFile("dist/" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", cacheControl)
	w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, path.Base(name), time.Time{}, bytes.NewReader(body))
}
