package management

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestSubscriptionAppEmbeddedAssets(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(managementSubscriptionRoute, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
	registerSubscriptionApp(mux)
	get := func(path string, want int) *httptest.ResponseRecorder {
		t.Helper()
		result := httptest.NewRecorder()
		mux.ServeHTTP(result, httptest.NewRequest(http.MethodGet, path, nil))
		if result.Code != want {
			t.Fatalf("GET %s returned %d, want %d", path, result.Code, want)
		}
		return result
	}
	index := get("/", http.StatusOK)
	if !strings.Contains(index.Body.String(), "Peer subscriptions") {
		t.Fatal("root did not serve the subscription app")
	}
	re := regexp.MustCompile(`/assets/[^"'<> ]+\.(?:js|css)`)
	links := re.FindAllString(index.Body.String(), -1)
	if len(links) != 2 {
		t.Fatalf("expected compiled script and stylesheet, got %v", links)
	}
	for _, asset := range links {
		response := get(asset, http.StatusOK)
		if response.Body.Len() == 0 || !strings.Contains(response.Header().Get("Cache-Control"), "immutable") {
			t.Fatalf("invalid production asset %s", asset)
		}
	}
	get("/assets/missing.js", http.StatusNotFound)
	get("/api/v1/peers/example/subscription", http.StatusUnauthorized)
}
