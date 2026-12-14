package tests

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPrometheusMetricsEndpoints(t *testing.T) {
	binary, site, stop := startStreamingTestSite(t)
	defer stop()
	conn, reader := dialIHAVEPeer(t, binary, site)
	defer conn.Close()
	const id = "<Metrics.Fixture@Example.NET>"
	offerArticle(t, conn, reader, id, ihaveArticle(id, "local.carried", time.Now(), "", "body\r\n"), 235)

	if err := os.WriteFile(filepath.Join(site, "metrics.token"), []byte("fixture-metrics-token\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, setting := range [][2]string{
		{"management.address", "127.0.0.1:0"}, {"management.enabled", "true"},
		{"metrics.address", "127.0.0.1:0"}, {"metrics.enabled", "true"}, {"metrics.token-file", "metrics.token"},
	} {
		controlTestCommand(t, binary, site, true, "operator", "config", "set", setting[0], setting[1])
	}
	status := controlTestCommand(t, binary, site, true, "stats")
	for _, line := range []string{"transit ihave reply p50: ", "transit ihave reply p99: "} {
		if !strings.Contains(status, line) || strings.Contains(status, line+"none") {
			t.Errorf("stats lack a measured %q:\n%s", strings.TrimSpace(line), status)
		}
	}
	if !strings.Contains(status, "transit check reply p50: none\n") {
		t.Errorf("stats report CHECK replies that were never sent:\n%s", status)
	}
	management := transitTestAddress(t, status, "management HTTPS")
	plain := transitTestAddress(t, status, "metrics HTTP")

	transport := &http.Transport{TLSClientConfig: transitTestCertificate(t, site), DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: daemonWait(5 * time.Second)}
	get := func(url string, auth func(*http.Request), want int) string {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		if auth != nil {
			auth(req)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != want {
			t.Fatalf("GET %s gave status %d, want %d: %s", url, resp.StatusCode, want, body)
		}
		if want == http.StatusOK && !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain; version=0.0.4") {
			t.Errorf("GET %s has content type %q", url, resp.Header.Get("Content-Type"))
		}
		return string(body)
	}
	bearer := func(token string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
	}

	secured := "https://" + management + "/metrics"
	get(secured, nil, http.StatusUnauthorized)
	get(secured, bearer("wrong-token"), http.StatusUnauthorized)
	// A peer's own login is not enough to read every peer's metrics.
	get(secured, func(r *http.Request) { r.SetBasicAuth("feed-login", "fixture-secret") }, http.StatusUnauthorized)
	for _, body := range []string{
		get(secured, bearer("fixture-metrics-token"), http.StatusOK),
		get("http://"+plain+"/metrics", nil, http.StatusOK),
	} {
		for _, want := range []string{
			"# TYPE gonn_articles_total counter\n",
			"gonn_articles_total{decision=\"accepted\"} 1\n",
			"gonn_filing_items_total 1\n",
			"gonn_spool_syncs_total{buffer=\"default\"} ",
			"# TYPE gonn_transit_reply_duration_seconds histogram\n",
			"gonn_transit_reply_duration_seconds_count{command=\"ihave\"} 1\n",
			"gonn_transit_reply_duration_seconds_bucket{command=\"ihave\",le=\"+Inf\"} 1\n",
			"# TYPE gonn_filing_batch_duration_seconds histogram\n",
			"gonn_filing_batch_duration_seconds_count 1\n",
		} {
			if !strings.Contains(body, want) {
				t.Errorf("metrics lack %q:\n%s", strings.TrimSpace(want), body)
			}
		}
	}

	// A rotated token applies without a reload.
	if err := os.WriteFile(filepath.Join(site, "metrics.token"), []byte("rotated-token"), 0600); err != nil {
		t.Fatal(err)
	}
	get(secured, bearer("fixture-metrics-token"), http.StatusUnauthorized)
	get(secured, bearer("rotated-token"), http.StatusOK)
	// A token file made readable by others while the daemon runs is not
	// used.
	if err := os.Chmod(filepath.Join(site, "metrics.token"), 0640); err != nil {
		t.Fatal(err)
	}
	get(secured, bearer("rotated-token"), http.StatusServiceUnavailable)
	if err := os.Chmod(filepath.Join(site, "metrics.token"), 0600); err != nil {
		t.Fatal(err)
	}
	get(secured, bearer("rotated-token"), http.StatusOK)

	// Without a token file the HTTPS endpoint does not exist, and disabling
	// the plain listener closes it.
	controlTestCommand(t, binary, site, true, "operator", "config", "set", "metrics.token-file", "")
	controlTestCommand(t, binary, site, true, "operator", "config", "set", "metrics.enabled", "false")
	get(secured, bearer("rotated-token"), http.StatusNotFound)
	if status := controlTestCommand(t, binary, site, true, "stats"); !strings.Contains(status, "metrics HTTP: \n") {
		t.Errorf("disabled metrics listener still listed:\n%s", status)
	}
	if _, err := client.Get("http://" + plain + "/metrics"); err == nil {
		t.Error("disabled metrics listener still answers")
	}
}
