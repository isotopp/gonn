package tests

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/site"
)

// webSetting is a setting as the web interface shows it.
type webSetting struct {
	Mark  string     `json:"mark"`
	State site.State `json:"state"`
}

// The settings on the way that a browser takes: what the page is made from, a change, a
// refusal by the daemon, a reload, and their entries in the journal.
func TestWebAdminSettings(t *testing.T) {
	t.Parallel()
	binary, dir := buildControlTestBinary(t), shortControlTestDir(t)
	initControlTestSite(t, binary, dir)
	process, stopped := startLoggedControlTestProcess(t, binary, dir, &daemonLog{}, "--login.deadline", "45s")
	defer stopControlTestProcess(t, process, stopped)
	gonn := func(args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, dir, true, args...)
	}
	secret := filepath.Join(t.TempDir(), "password")
	writeFile(t, secret, "admin-secret\n")
	gonn("admin", "add", "kris", "--password-file", secret)
	gonn("config", "set", "web.address", "127.0.0.1:0")
	gonn("config", "set", "web.admin", "true")
	gonn("config", "set", "web.enabled", "true")
	kris := &adminBrowser{
		t: t, base: "https://" + transitTestAddress(t, gonn("stats"), "management HTTPS"),
		client: &http.Client{Transport: &http.Transport{TLSClientConfig: transitTestCertificate(t, dir), DisableKeepAlives: true}, Timeout: daemonGuard()},
	}
	kris.build = regexp.MustCompile(`src="/admin/v1/assets/([^"]+)\.js"`).FindStringSubmatch(kris.call(http.StatusOK, "GET", "/admin/", ""))[1]
	kris.call(http.StatusOK, "POST", "/admin/api/session", `{"name":"kris","password":"admin-secret"}`)

	show := func(key string) (setting webSetting) {
		t.Helper()
		if err := json.Unmarshal([]byte(kris.call(http.StatusOK, "GET", "/admin/api/settings/"+key, "")), &setting); err != nil {
			t.Fatal(err)
		}
		return setting
	}
	put := func(want int, key, value string) string {
		t.Helper()
		kris.mark = show(key).Mark
		defer func() { kris.mark = "" }()
		return kris.call(want, "PUT", "/admin/api/settings/"+key, `{"value":"`+value+`"}`)
	}

	// The command and the web say the same of a setting.
	var command struct {
		Settings []site.State `json:"settings"`
		Paths    []site.State `json:"paths"`
	}
	decodeOne(t, gonn("config", "show", "--sources", "--output", "json"), &command)
	var web struct {
		Settings []webSetting
		Paths    []site.State
	}
	if err := json.Unmarshal([]byte(kris.call(http.StatusOK, "GET", "/admin/api/settings", "")), &web); err != nil {
		t.Fatal(err)
	}
	if len(command.Settings) != len(site.Settings()) || len(web.Settings) != len(command.Settings) {
		t.Errorf("%d settings by the command and %d by the web; want %d", len(command.Settings), len(web.Settings), len(site.Settings()))
	}
	if len(web.Paths) != 4 || !reflect.DeepEqual(web.Paths, command.Paths) {
		t.Errorf("the paths by the web: %+v; by the command: %+v", web.Paths, command.Paths)
	}
	if output := controlTestCommand(t, binary, dir, false, "config", "show", "--output", "json"); !strings.Contains(output, "only with --sources") {
		t.Errorf("config show as JSON without sources: %s", output)
	}
	if deadline := show("login.deadline").State; deadline.Value != "45s" || deadline.SetBy != "--login.deadline" || deadline.Waiting != nil {
		t.Errorf("a setting from a flag: %+v", deadline)
	}

	if got := put(http.StatusOK, "articles.max-bytes", "200000"); !strings.Contains(got, "updated articles.max-bytes") {
		t.Errorf("a change: %s", got)
	}
	if got := put(http.StatusUnprocessableEntity, "articles.max-bytes", "lots"); !strings.Contains(got, "articles.max-bytes must be") {
		t.Errorf("a wrong value: %s", got)
	}
	if got := put(http.StatusUnprocessableEntity, "mail.ca-file", "/tmp/evil"); !strings.Contains(got, "the web may not change mail.ca-file") {
		t.Errorf("a file: %s", got)
	}
	taken := transitTestAddress(t, gonn("stats"), "NNTP implicit TLS")
	if got := put(http.StatusUnprocessableEntity, "nntp.starttls", taken); !strings.Contains(got, "gonn cannot listen on "+taken) {
		t.Errorf("an address in use: %s", got)
	}

	// What somebody writes into site.yaml waits until the reload.
	editSiteConfig(t, dir, func(cfg *site.Config) {
		cfg.Articles.MaxBytes = 300000
		cfg.Sync.Interval = "3s"
	})
	if max := show("articles.max-bytes").State; max.Value != "200000" || max.Waiting == nil || *max.Waiting != "300000" {
		t.Errorf("before the reload: %+v", max)
	}
	kris.call(http.StatusOK, "POST", "/admin/api/reload", "{}")
	if max := show("articles.max-bytes").State; max.Value != "300000" || max.Waiting != nil {
		t.Errorf("after the reload: %+v", max)
	}
	if interval := show("sync.interval").State; interval.Waiting == nil || *interval.Waiting != "3s" {
		t.Errorf("a setting for a restart: %+v", interval)
	}
	// The password itself, where the name of its file belongs, gets into no answer.
	const mistake = "hunter2-mistake"
	before, err := os.ReadFile(filepath.Join(dir, site.File))
	if err != nil {
		t.Fatal(err)
	}
	editSiteConfig(t, dir, func(cfg *site.Config) {
		cfg.Mail = site.MailSettings{Server: "mail.example.net", Username: "gonn", PasswordFile: mistake, From: "news@example.net"}
	})
	if got := kris.call(http.StatusUnprocessableEntity, "POST", "/admin/api/reload", "{}"); !strings.Contains(got, "the file of mail.password-file is not there") {
		t.Errorf("a password in place of its file: %s", got)
	}
	for _, path := range []string{"settings", "settings/mail.password-file", "journal"} {
		if got := kris.call(http.StatusOK, "GET", "/admin/api/"+path, ""); strings.Contains(got, mistake) || !strings.Contains(got, "mail.password-file") {
			t.Errorf("%s has the password, or not the setting: %s", path, got)
		}
	}
	writeFile(t, filepath.Join(dir, site.File), string(before))

	writeFile(t, filepath.Join(dir, site.File), "nntp: [not closed\n")
	if got := kris.call(http.StatusUnprocessableEntity, "POST", "/admin/api/reload", "{}"); !strings.Contains(got, "site.yaml") {
		t.Errorf("a broken file: %s", got)
	}
	if got := kris.call(http.StatusOK, "GET", "/admin/api/settings", ""); !strings.Contains(got, `"site_yaml_error":"`) {
		t.Errorf("nothing says that the file is broken")
	}
	if got := kris.call(http.StatusOK, "GET", "/admin/api/connected", ""); got != `{"inbound_peers":0,"outbound_peers":0,"readers":0,"web_readers":0,"admins":1}`+"\n" {
		t.Errorf("connected: %s", got)
	}

	var journal struct {
		Entries []struct{ By, Action, Error string }
	}
	if err := json.Unmarshal([]byte(kris.call(http.StatusOK, "GET", "/admin/api/journal?by=kris", "")), &journal); err != nil {
		t.Fatal(err)
	}
	count := map[string]int{}
	for _, entry := range journal.Entries {
		outcome := "done"
		if entry.Error != "" {
			outcome = "refused"
		}
		count[entry.Action+" "+outcome]++
	}
	if len(count) != 4 || count["config.set done"] != 1 || count["config.set refused"] != 3 || count["reload done"] != 1 || count["reload refused"] != 2 {
		t.Errorf("the journal: %v in %+v", count, journal.Entries)
	}
}
