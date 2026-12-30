package tests

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// adminBrowser is a browser with the admin app, apart from the app.
type adminBrowser struct {
	t      *testing.T
	client *http.Client
	base   string
	build  string
	cookie string
	// mark is that of the thing that the next requests change.
	mark string
}

// call sends a request with try, and checks the status.
func (b *adminBrowser) call(want int, method, path, body string, headers ...string) string {
	b.t.Helper()
	status, text := b.try(method, path, body, headers...)
	if status != want {
		b.t.Fatalf("%s %s = %d %s; want %d", method, path, status, text, want)
	}
	return text
}

// try sends a request, keeps the cookie of the answer, and returns its status and body.
// Each header is "Name: value".
func (b *adminBrowser) try(method, path, body string, headers ...string) (int, string) {
	b.t.Helper()
	r, err := http.NewRequestWithContext(b.t.Context(), method, b.base+path, strings.NewReader(body))
	if err != nil {
		b.t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	r.Header.Set("Gonn-Build", b.build)
	if b.mark != "" {
		r.Header.Set("Gonn-Mark", b.mark)
	}
	if b.cookie != "" {
		r.Header.Set("Cookie", b.cookie)
	}
	for _, header := range headers {
		name, value, _ := strings.Cut(header, ": ")
		r.Header.Set(name, value)
	}
	resp, err := b.client.Do(r)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	text, err := io.ReadAll(resp.Body)
	if err != nil {
		b.t.Fatal(err)
	}
	for _, set := range resp.Cookies() {
		b.cookie = set.Name + "=" + set.Value
	}
	return resp.StatusCode, string(text)
}

// The way from no account to a login over HTTPS, what each kind of account sees, and
// that a change by a command counts at the next request.
func TestWebAdminInterface(t *testing.T) {
	t.Parallel()
	binary, site := buildControlTestBinary(t), shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	log := &daemonLog{}
	process, stopped := startLoggedControlTestProcess(t, binary, site, log)
	defer stopControlTestProcess(t, process, stopped)
	gonn := func(args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, site, true, args...)
	}
	gonn("config", "set", "web.address", "127.0.0.1:0")
	gonn("config", "set", "web.enabled", "true")
	transport := &http.Transport{TLSClientConfig: transitTestCertificate(t, site), DisableKeepAlives: true}
	address := "https://" + transitTestAddress(t, gonn("stats"), "management HTTPS")
	kris := &adminBrowser{t: t, client: &http.Client{Transport: transport, Timeout: daemonGuard()}, base: address}

	const session, right, wrong = "/admin/api/session", `{"name":"kris","password":"admin-secret"}`, `{"name":"kris","password":"wrong-secret"}`
	kris.call(http.StatusNotFound, "GET", "/admin/", "")
	kris.call(http.StatusNotFound, "POST", session, right)
	gonn("config", "set", "web.admin", "true")
	script := regexp.MustCompile(`src="/admin/v1/assets/([^"]+)\.js"`).FindStringSubmatch(kris.call(http.StatusOK, "GET", "/admin/", ""))
	if script == nil {
		t.Fatal("the page has no script")
	}
	kris.build = script[1]
	if got := kris.call(http.StatusUnauthorized, "GET", session, ""); !strings.Contains(got, "gonn admin add") {
		t.Errorf("without an account: %s", got)
	}

	secret := filepath.Join(t.TempDir(), "password")
	writeFile(t, secret, "admin-secret\n")
	gonn("admin", "add", "kris", "--password-file", secret)
	gonn("admin", "add", "zoe", "--read-only", "--password-file", secret)
	kris.call(http.StatusUnauthorized, "POST", session, wrong)
	if got := kris.call(http.StatusOK, "POST", session, right); got != `{"name":"kris","access":"full"}`+"\n" {
		t.Errorf("login: %s", got)
	}
	zoe := *kris
	zoe.call(http.StatusOK, "POST", session, strings.Replace(right, "kris", "zoe", 1))

	var present struct {
		Name, Version string
		Listeners     struct {
			ManagementHTTPS string `json:"management_https"`
		}
	}
	if err := json.Unmarshal([]byte(zoe.call(http.StatusOK, "GET", "/admin/api/site", "")), &present); err != nil ||
		present.Name == "" || present.Version == "" || "https://"+present.Listeners.ManagementHTTPS != address {
		t.Errorf("the site: %+v, %v", present, err)
	}
	// The site is new, so gonn can read all, and the feed cannot have stopped yet. What
	// else is true depends on the machine: its GnuPG and its free space.
	var attention struct {
		Items []struct{ Name, Severity, Text, Chapter string }
	}
	if err := json.Unmarshal([]byte(zoe.call(http.StatusOK, "GET", "/admin/api/attention", "")), &attention); err != nil || attention.Items == nil {
		t.Errorf("what needs attention: %+v, %v", attention, err)
	}
	for _, item := range attention.Items {
		if item.Name != "control-checks-off" && item.Name != "free-space-low" || item.Severity == "" || item.Text == "" || item.Chapter == "" {
			t.Errorf("a new site needs attention: %+v", item)
		}
	}
	var overview struct {
		Articles *struct{ Accepted *int64 }
		Peers    []any
	}
	if err := json.Unmarshal([]byte(zoe.call(http.StatusOK, "GET", "/admin/api/overview", "")), &overview); err != nil ||
		overview.Articles == nil || overview.Articles.Accepted == nil || overview.Peers == nil {
		t.Errorf("the overview: %+v, %v", overview, err)
	}
	var stats, command map[string]any
	if err := json.Unmarshal([]byte(kris.call(http.StatusOK, "GET", "/admin/api/stats", "")), &stats); err != nil {
		t.Fatal(err)
	}
	decodeOne(t, gonn("stats", "--output", "json"), &command)
	if command["legacy_peers"] == nil || len(stats) != len(command) {
		t.Errorf("the statistics have %d fields; those of gonn stats have %d", len(stats), len(command))
	}
	if got := zoe.call(http.StatusOK, "GET", "/admin/api/stats", ""); !strings.Contains(got, `"admission":{"state":"running"`) || strings.Contains(got, "legacy_peers") {
		t.Errorf("the statistics for a read-only account: %s", got)
	}
	// There is no value yet, but the free space is a series that the history will have.
	var history struct {
		Step   int
		Series []struct{ Values []*float64 }
	}
	waitUntil(t, "the history is open", func() (bool, any) {
		status, body := zoe.try("GET", "/admin/api/metrics/history?from=-3600&step=60&series=gonn_storage_free_bytes", "")
		if status == http.StatusServiceUnavailable && strings.Contains(body, `"no_history"`) {
			return false, body
		}
		if err := json.Unmarshal([]byte(body), &history); status != http.StatusOK || err != nil || history.Step != 60 || len(history.Series) != 1 {
			t.Fatalf("the history: %d %s, %v", status, body, err)
		}
		return true, nil
	})
	if got := zoe.call(http.StatusForbidden, "GET", "/admin/api/journal", ""); !strings.Contains(got, `"read_only"`) {
		t.Errorf("the journal for a read-only account: %s", got)
	}
	if got := kris.call(http.StatusOK, "GET", "/admin/api/journal?about=zoe", ""); !strings.Contains(got, "admin.add") {
		t.Errorf("the journal: %s", got)
	}

	gonn("group", "add", "local.pattern")
	const trial = "/admin/api/patterns/try"
	if got := kris.call(http.StatusOK, "POST", trial, `{"patterns":"local.pattern,!comp.*"}`); got != `{"valid":true,"count":1,"groups":["local.pattern"]}`+"\n" {
		t.Errorf("patterns: %s", got)
	}
	if got := kris.call(http.StatusOK, "POST", trial, `{"patterns":"local.."}`); !strings.Contains(got, `"valid":false,"problem":"invalid group pattern`) {
		t.Errorf("a wrong pattern: %s", got)
	}

	gonn("admin", "disable", "zoe")
	zoe.call(http.StatusUnauthorized, "GET", "/admin/api/stats", "")
	gonn("config", "set", "web.admin", "false")
	kris.call(http.StatusNotFound, "GET", "/admin/api/stats", "")
	gonn("config", "set", "web.admin", "true")
	kris.call(http.StatusUnauthorized, "GET", "/admin/api/stats", "")

	if lines := matchingLines(log, "login failed"); len(lines) != 1 || !strings.Contains(lines[0], "service=admin user=kris addr=127.0.0.1") {
		t.Errorf("failed logins in the log: %q", lines)
	}
	if lines := matchingLines(log, "login succeeded"); len(lines) != 2 || !strings.Contains(lines[0], "service=admin user=kris access=full addr=127.0.0.1") ||
		!strings.Contains(lines[1], "service=admin user=zoe access=read-only addr=127.0.0.1") {
		t.Errorf("logins in the log: %q", lines)
	}
	if text := strings.Join(log.lines(), "\n"); strings.Contains(text, "admin-secret") || strings.Contains(text, "wrong-secret") {
		t.Errorf("the log has a password:\n%s", text)
	}
}
