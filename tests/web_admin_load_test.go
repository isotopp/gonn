package tests

import (
	"net/http"
	"path/filepath"
	"regexp"
	"sync"
	"testing"
	"time"
)

// startAdmins lets n browsers show the overview of the web admin interface until stop is
// called, which returns how many answers they got. They ask as often as the app does.
func startAdmins(t *testing.T, binary, site string, n int) (stop func() int) {
	t.Helper()
	gonn := func(args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, site, true, args...)
	}
	gonn("config", "set", "web.address", "127.0.0.1:0")
	gonn("config", "set", "web.admin", "true")
	gonn("config", "set", "web.enabled", "true")
	secret := filepath.Join(t.TempDir(), "password")
	writeFile(t, secret, "admin-secret\n")
	gonn("admin", "add", "load", "--password-file", secret)
	first := &adminBrowser{t: t, base: "https://" + transitTestAddress(t, gonn("stats"), "management HTTPS"),
		client: &http.Client{Transport: &http.Transport{TLSClientConfig: transitTestCertificate(t, site), ForceAttemptHTTP2: true}, Timeout: daemonGuard()}}
	script := regexp.MustCompile(`src="/admin/v1/assets/([^"]+)\.js"`).FindStringSubmatch(first.call(http.StatusOK, "GET", "/admin/", ""))
	if script == nil {
		t.Fatal("the page has no script")
	}
	first.build = script[1]
	first.call(http.StatusOK, "POST", "/admin/api/session", `{"name":"load","password":"admin-secret"}`)

	quit := make(chan struct{})
	var running sync.WaitGroup
	answers := make([]int, n)
	for i := range n {
		browser := *first
		running.Go(func() {
			// attentionEvery and numbersEvery of web/admin/src/logic/overview.ts.
			tick := time.NewTicker(4 * time.Second)
			defer tick.Stop()
			for round := 0; ; round++ {
				paths := []string{"attention"}
				if round%2 == 0 {
					paths = append(paths, "site", "overview")
				}
				for _, path := range paths {
					if status, body := browser.try("GET", "/admin/api/"+path, ""); status != http.StatusOK {
						t.Errorf("%s beside the load: %d %s", path, status, body)
						return
					}
					answers[i]++
				}
				select {
				case <-quit:
					return
				case <-tick.C:
				}
			}
		})
	}
	return func() int {
		close(quit)
		running.Wait()
		sum := 0
		for _, n := range answers {
			sum += n
		}
		return sum
	}
}
