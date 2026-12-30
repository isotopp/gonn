package tests

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Each change of a group from the browser, through the daemon's own actions: what it
// does, its entry in the journal, and what gonn refuses.
func TestWebAdminGroups(t *testing.T) {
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
	secret := filepath.Join(t.TempDir(), "password")
	writeFile(t, secret, "admin-secret\n")
	gonn("admin", "add", "kris", "--password-file", secret)
	gonn("peer", "outbound", "set", "down", "127.0.0.1:1", "login", "--password-file", secret)
	gonn("peer", "subscription", "limit", "down", "local.*")
	gonn("peer", "subscription", "request", "down", "*")
	gonn("peer", "pause", "down")
	for _, set := range [][2]string{{"web.address", "127.0.0.1:0"}, {"web.enabled", "true"}, {"web.admin", "true"}} {
		gonn("config", "set", set[0], set[1])
	}
	transport := &http.Transport{TLSClientConfig: transitTestCertificate(t, site), DisableKeepAlives: true}
	kris := &adminBrowser{t: t, client: &http.Client{Transport: transport, Timeout: daemonGuard()},
		base: "https://" + transitTestAddress(t, gonn("stats"), "management HTTPS")}
	kris.build = regexp.MustCompile(`src="/admin/v1/assets/([^"]+)\.js"`).FindStringSubmatch(kris.call(http.StatusOK, "GET", "/admin/", ""))[1]
	kris.call(http.StatusOK, "POST", "/admin/api/session", `{"name":"kris","password":"admin-secret"}`)

	const group = "/admin/api/groups/local.c%2B%2B"
	look := func() {
		t.Helper()
		var present struct{ Mark string }
		if err := json.Unmarshal([]byte(kris.call(http.StatusOK, "GET", group, "")), &present); err != nil || present.Mark == "" {
			t.Fatal(present, err)
		}
		kris.mark = present.Mark
	}
	list := func(want string) {
		t.Helper()
		if got := gonn("group", "list"); got != want {
			t.Errorf("group list: %q; want %q", got, want)
		}
	}
	kris.call(http.StatusNotFound, "GET", group, "")
	kris.mark = "none"
	kris.call(http.StatusOK, "POST", group, `{"moderated":true,"submission":"plain","description":"The language"}`)
	list("local.c++\tmoderated (plain)\tThe language\n")
	kris.call(http.StatusConflict, "POST", group, `{}`) // It is there now.
	look()
	kris.call(http.StatusOK, "POST", group+"/description", `{"description":"C++, and nothing else"}`)
	list("local.c++\tmoderated (plain)\tC++, and nothing else\n")

	// A command between loading and saving.
	look()
	gonn("group", "describe", "local.c++", "By a command")
	if got := kris.call(http.StatusConflict, "POST", group+"/moderation", `{"moderated":false}`); !strings.Contains(got, `"changed"`) || !strings.Contains(got, "By a command") {
		t.Errorf("after a command: %s", got)
	}
	look()
	kris.call(http.StatusOK, "POST", group+"/moderation", `{"moderated":true,"submission":"wrapped"}`)
	list("local.c++\tmoderated (wrapped)\tBy a command\n")

	var uses struct {
		Storage struct{ Rule, To string }
		Peers   []struct {
			Name   string
			Paused bool
		}
		Moderator struct{ Problem string }
	}
	if err := json.Unmarshal([]byte(kris.call(http.StatusOK, "GET", group+"/uses", "")), &uses); err != nil || uses.Storage.Rule == "" || uses.Storage.To == "" ||
		len(uses.Peers) != 1 || uses.Peers[0].Name != "down" || !uses.Peers[0].Paused || uses.Moderator.Problem == "" {
		t.Errorf("uses: %+v, %v", uses, err)
	}
	if got := gonn("group", "show", "local.c++"); !strings.Contains(got, "peers that get it: down (paused)\n") {
		t.Errorf("group show: %s", got)
	}

	// An edit by hand that nobody loaded.
	file := filepath.Join(site, "groups.yaml")
	saved, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, file, strings.Replace(string(saved), "By a command", "By hand", 1))
	look()
	for _, change := range [][3]string{
		{"POST", group + "/description", `{"description":"x"}`}, {"POST", group + "/moderation", `{"moderated":false}`}, {"DELETE", group, ""},
	} {
		if got := kris.call(http.StatusUnprocessableEntity, change[0], change[1], change[2]); !strings.Contains(got, "groups.yaml has changes that are not loaded yet; run gonn reload") {
			t.Errorf("%s %s with an edit by hand: %s", change[0], change[1], got)
		}
	}
	gonn("reload")
	list("local.c++\tmoderated (wrapped)\tBy hand\n")

	if got := kris.call(http.StatusOK, "GET", group+"/removal", ""); !strings.Contains(got, "Readers no longer see the group") {
		t.Errorf("the text before a removal: %s", got)
	}
	look()
	kris.call(http.StatusOK, "DELETE", group, "")
	list("")
	kris.call(http.StatusConflict, "DELETE", group, "")
	kris.mark = "none"
	const cancel = "/admin/api/groups/control.cancel"
	if got := kris.call(http.StatusUnprocessableEntity, "POST", cancel, `{}`); !strings.Contains(got, "is a control group") {
		t.Errorf("a control group: %s", got)
	}

	var entered []string
	var journal struct {
		Entries []struct {
			By, Action string
			About      []string
			Error      string
		}
	}
	if err := json.Unmarshal([]byte(kris.call(http.StatusOK, "GET", "/admin/api/journal?by=kris", "")), &journal); err != nil {
		t.Fatal(err)
	}
	for _, entry := range journal.Entries {
		result := ""
		if entry.Error != "" {
			result = " failed"
		}
		entered = append(entered, entry.Action+" "+strings.Join(entry.About, ",")+result)
	}
	if got, want := strings.Join(entered, "\n"), strings.Join([]string{
		"group.add control.cancel failed", "group.remove local.c++",
		"group.remove local.c++ failed", "group.moderate local.c++ failed", "group.describe local.c++ failed",
		"group.moderate local.c++", "group.describe local.c++", "group.add local.c++",
	}, "\n"); got != want {
		t.Errorf("the journal has\n%s\nwant\n%s", got, want)
	}
}
