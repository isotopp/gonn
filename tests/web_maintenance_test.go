package tests

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The maintenance jobs on the way that a browser takes: each from its start to its end
// in the journal, and a check that finds damage, which the overview then has.
func TestWebMaintenance(t *testing.T) {
	t.Parallel()
	binary, site, dir := newArticleSite(t)
	setDaemonEnv(t, "GONN_METADATA_CHECK_AT_START", "false")
	process, stopped := startLoggedControlTestProcess(t, binary, site, &daemonLog{})
	gonn := func(args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, site, true, args...)
	}
	secret := filepath.Join(t.TempDir(), "password")
	writeFile(t, secret, "admin-secret\n")
	gonn("admin", "add", "kris", "--password-file", secret)
	gonn("config", "set", "web.address", "127.0.0.1:0")
	gonn("config", "set", "web.admin", "true")
	gonn("config", "set", "web.enabled", "true")
	open := func() *adminBrowser {
		t.Helper()
		kris := &adminBrowser{
			t: t, base: "https://" + transitTestAddress(t, gonn("stats"), "management HTTPS"),
			client: &http.Client{Transport: &http.Transport{TLSClientConfig: transitTestCertificate(t, site), DisableKeepAlives: true}, Timeout: daemonGuard()},
		}
		kris.build = regexp.MustCompile(`src="/admin/v1/assets/([^"]+)\.js"`).FindStringSubmatch(kris.call(http.StatusOK, "GET", "/admin/", ""))[1]
		kris.call(http.StatusOK, "POST", "/admin/api/session", `{"name":"kris","password":"admin-secret"}`)
		return kris
	}
	type job struct {
		State   string
		Failure struct{ Code, Text string }
		Answer  struct{ Text string }
	}
	// run starts a job, and returns what became of it.
	run := func(kris *adminBrowser, name string) (ended job) {
		t.Helper()
		var started struct{ ID json.Number }
		if err := json.Unmarshal([]byte(kris.call(http.StatusOK, "POST", "/admin/api/maintenance/"+name, "{}")), &started); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, "the end of "+name, func() (bool, any) {
			ended = job{}
			if err := json.Unmarshal([]byte(kris.call(http.StatusOK, "GET", "/admin/api/jobs/"+started.ID.String(), "")), &ended); err != nil {
				t.Fatal(err)
			}
			return ended.State != "running", ended
		})
		return ended
	}
	type page struct {
		Search struct {
			Complete bool
			Rebuild  *struct{}
		}
		Last map[string]struct{ By, Error, Details string }
	}
	look := func(kris *adminBrowser) (now page) {
		t.Helper()
		if err := json.Unmarshal([]byte(kris.call(http.StatusOK, "GET", "/admin/api/maintenance", "")), &now); err != nil {
			t.Fatal(err)
		}
		return now
	}

	kris := open()
	if now := look(kris); len(now.Last) != 0 {
		t.Errorf("before the first job: %+v", now.Last)
	}
	waitUntil(t, "the header file", func() (bool, any) { now := look(kris); return now.Search.Complete, now })
	for name, want := range map[string]string{
		"expiry": "cleared 0 body references", "check": "article store ok, checked in ", "header-file": "gonn makes the header file again",
	} {
		if ended := run(kris, name); ended.State != "done" || !strings.Contains(ended.Answer.Text, want) {
			t.Errorf("%s: %+v; want %q", name, ended, want)
		}
	}
	waitUntil(t, "the new header file", func() (bool, any) { now := look(kris); return now.Search.Rebuild == nil && now.Search.Complete, now })
	now := look(kris)
	for _, action := range []string{"operator.expire", "storage.check", "search.rebuild"} {
		if last, found := now.Last[action]; !found || last.By != "kris" || last.Error != "" {
			t.Errorf("the last %s: %+v, %v", action, last, found)
		}
	}
	if expiry, check := now.Last["operator.expire"].Details, now.Last["storage.check"].Details; !strings.HasPrefix(expiry, "cleared 0 body references") ||
		!strings.HasPrefix(check, "metadata database ok, checked in ") || !strings.Contains(check, "; article store ok, checked in ") {
		t.Errorf("their results: %q and %q", expiry, check)
	}
	gonn("storage", "check")
	if last := look(kris).Last["storage.check"]; last.By != "command" {
		t.Errorf("after the command: %+v", last)
	}
	gonn("config", "set", "search.enabled", "false")
	if ended := run(kris, "header-file"); ended.State != "failed" || !strings.Contains(ended.Failure.Text, "search is off") {
		t.Errorf("without a header file: %+v", ended)
	}
	stopControlTestProcess(t, process, stopped)

	damageMiddle(t, largest(t, dir, "*.sst"))
	process, stopped = startLoggedControlTestProcess(t, binary, site, &daemonLog{})
	defer stopControlTestProcess(t, process, stopped)
	kris = open()
	if ended := run(kris, "check"); ended.State != "failed" || ended.Failure.Code != "refused" ||
		!strings.Contains(ended.Failure.Text, "The article store is damaged, so gonn takes no articles") || strings.Contains(ended.Failure.Text, site) {
		t.Errorf("damage: %+v", ended)
	}
	if last := look(kris).Last["storage.check"]; last.By != "kris" || !strings.Contains(last.Error, "admission stopped until a restart") {
		t.Errorf("the journal after damage: %+v", last)
	}
	if got := kris.call(http.StatusOK, "GET", "/admin/api/attention", ""); !strings.Contains(got, `"admission-stopped"`) {
		t.Errorf("the overview after damage: %s", got)
	}
	if ended := run(kris, "expiry"); ended.State != "failed" || !strings.Contains(ended.Failure.Text, "expiry skips its writes until a restart") {
		t.Errorf("expiry after damage: %+v", ended)
	}
}
