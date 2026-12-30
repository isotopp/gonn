package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Each decision on unknown groups from the browser, through the daemon's own actions:
// what it does, its entry in the journal, and that nothing is decided that the page did
// not show.
func TestWebAdminUnknownGroups(t *testing.T) {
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
	gonn("group", "add", "alt.carried")
	for _, set := range [][2]string{{"web.address", "127.0.0.1:0"}, {"web.enabled", "true"}, {"web.admin", "true"}} {
		gonn("config", "set", set[0], set[1])
	}
	configureIHAVEPeer(t, binary, site)
	in, reader := dialIHAVEPeer(t, binary, site)
	defer in.Close()
	sent := 0
	offer := func(newsgroups, extra string) {
		t.Helper()
		sent++
		id := fmt.Sprintf("<%d@example.net>", sent)
		raw := strings.Replace(ihaveArticle(id, newsgroups, time.Now(), extra, "fixture\r\n"), "poster@", fmt.Sprintf("poster%d@", sent), 1)
		offerArticle(t, in, reader, id, raw, 437) // The site has no group junk, and counts all the same.
	}
	propose := func(newsgroups, extra string) {
		t.Helper()
		for range 3 {
			offer(newsgroups, extra)
		}
	}
	transport := &http.Transport{TLSClientConfig: transitTestCertificate(t, site), DisableKeepAlives: true}
	kris := &adminBrowser{t: t, client: &http.Client{Transport: transport, Timeout: daemonGuard()},
		base: "https://" + transitTestAddress(t, gonn("stats"), "management HTTPS")}
	kris.build = regexp.MustCompile(`src="/admin/v1/assets/([^"]+)\.js"`).FindStringSubmatch(kris.call(http.StatusOK, "GET", "/admin/", ""))[1]
	kris.call(http.StatusOK, "POST", "/admin/api/session", `{"name":"kris","password":"admin-secret"}`)

	const unknown = "/admin/api/unknown"
	// look loads what the page shows of a proposal, or with "/like" of its hierarchy.
	look := func(path string) (shown string) {
		t.Helper()
		var present struct{ Mark, Shown string }
		if err := json.Unmarshal([]byte(kris.call(http.StatusOK, "GET", unknown+path, "")), &present); err != nil || present.Mark == "" || present.Shown == "" {
			t.Fatal(present, err)
		}
		kris.mark = present.Mark
		return `{"shown":"` + present.Shown + `"`
	}
	decide := func(want int, path, body, says string) {
		t.Helper()
		if got := kris.call(want, "POST", unknown+path, body); !strings.Contains(got, says) {
			t.Errorf("%s: %s; want %q", path, got, says)
		}
	}
	proposed := func(want string) {
		t.Helper()
		var list struct {
			NotKept string `json:"not_kept"`
			Groups  []struct{ Name string }
		}
		if err := json.Unmarshal([]byte(kris.call(http.StatusOK, "GET", unknown, "")), &list); err != nil || list.NotKept != "articles.junk is false" {
			t.Fatal(list, err)
		}
		var names []string
		for _, group := range list.Groups {
			names = append(names, group.Name)
		}
		if got := strings.Join(names, " "); got != want {
			t.Errorf("proposed are %q; want %q", got, want)
		}
	}

	propose("alt.a,alt.b,odd.a,odd.b,sci.odd,sci.gone", "")
	propose("alt.maybe", "Approved: x@example.net\r\n")
	offer("alt.waits", "Control: newgroup alt.waits moderated\r\n")
	proposed("alt.a alt.b alt.maybe alt.waits odd.a odd.b sci.gone sci.odd")

	// More articles do not matter.
	shown := look("/alt.waits")
	offer("alt.waits", "")
	decide(http.StatusOK, "/alt.waits/create", shown+"}", "created alt.waits, moderated")
	shown = look("/alt.maybe")
	decide(http.StatusUnprocessableEntity, "/alt.maybe/create", shown+"}", "may be moderated")
	decide(http.StatusOK, "/alt.maybe/create", shown+`,"moderated":false}`, `created alt.maybe\n`)

	// A proposal that comes between the question and the answer.
	shown = look("/alt.a/like")
	propose("alt.late", "")
	decide(http.StatusUnprocessableEntity, "/alt.a/create-like", shown+"}", "something has changed since the question; nothing was created")
	decide(http.StatusOK, "/alt.a/create-like", look("/alt.a/like")+"}", `created alt.a\ncreated alt.b\ncreated alt.late\n`)
	look("/odd.a/like")
	propose("odd.late", "")
	decide(http.StatusConflict, "/odd.a/junk-hierarchy", "", `"state":["odd.a","odd.b","odd.late"]`)
	proposed("odd.a odd.b odd.late sci.gone sci.odd")
	look("/odd.a/like")
	decide(http.StatusOK, "/odd.a/junk-hierarchy", "", `added odd.*\nadded odd\n`)

	// A command that settles the group, and one that changes what waits for it.
	shown = look("/sci.gone")
	gonn("group", "unknown", "create", "sci.gone")
	decide(http.StatusConflict, "/sci.gone/junk", "", `"mark":"none"`)
	decide(http.StatusConflict, "/sci.gone/create", shown+"}", `"mark":"none"`)
	if got := kris.call(http.StatusOK, "GET", unknown+"/sci.gone", ""); got != `{"settled":"the site carries the group"}`+"\n" {
		t.Errorf("a group that is settled: %s", got)
	}
	look("/sci.odd")
	offer("sci.odd", "Control: newgroup sci.odd\r\n")
	decide(http.StatusConflict, "/sci.odd/junk", "", `"newgroup"`)
	look("/sci.odd")
	decide(http.StatusOK, "/sci.odd/junk", "", `added sci.odd\n`)
	proposed("")
	if got, want := gonn("group", "list"), "alt.a\tunmoderated\nalt.b\tunmoderated\nalt.carried\tunmoderated\nalt.late\tunmoderated\nalt.maybe\tunmoderated\n"+
		"alt.waits\tmoderated (wrapped)\nsci.gone\tunmoderated\n"; got != want {
		t.Errorf("group list: %q; want %q", got, want)
	}

	const junk = "/admin/api/junk-list"
	kris.call(http.StatusOK, "POST", junk+"/add", `{"patterns":"alt.*, !alt.good.*"}`)
	kris.call(http.StatusUnprocessableEntity, "POST", junk+"/add", `{"patterns":"!alt.*"}`)
	kris.call(http.StatusOK, "POST", junk+"/remove", `{"patterns":"odd.*"}`)
	if got := kris.call(http.StatusUnprocessableEntity, "POST", junk+"/remove", `{"patterns":"odd.*"}`); !strings.Contains(got, "odd.* is not on the junk list") {
		t.Errorf("a pattern that is gone: %s", got)
	}
	var list struct {
		Patterns     []string
		Subscription string
	}
	if err := json.Unmarshal([]byte(kris.call(http.StatusOK, "GET", junk, "")), &list); err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(list.Patterns, " "), "odd sci.odd alt.* !alt.good.*"; got != want {
		t.Errorf("the junk list has %q; want %q", got, want)
	}
	if want := gonn("group", "junk", "list", "--as-subscription"); list.Subscription+"\n" != want {
		t.Errorf("the subscription is %q; that of the command %q", list.Subscription, want)
	}

	var journal struct {
		Entries []struct {
			Action  string
			About   []string
			Details string
			Error   string
		}
	}
	if err := json.Unmarshal([]byte(kris.call(http.StatusOK, "GET", "/admin/api/journal?by=kris", "")), &journal); err != nil {
		t.Fatal(err)
	}
	var entered []string
	for _, entry := range journal.Entries {
		line := strings.TrimSpace(entry.Action + " " + strings.Join(entry.About, ",") + " " + entry.Details)
		if entry.Error != "" {
			line += " failed"
		}
		entered = append(entered, line)
	}
	if got, want := strings.Join(entered, "\n"), strings.Join([]string{
		"group.junk.remove odd.* failed", "group.junk.remove odd.*", "group.junk.add !alt.* failed", "group.junk.add alt.*, !alt.good.*",
		"group.unknown.junk sci.odd what=group", "group.unknown.junk odd.a what=hierarchy",
		"group.unknown.create-like alt.a,alt.b,alt.late", "group.unknown.create-like alt.a failed",
		"group.unknown.create alt.maybe alt.maybe=unmoderated", "group.unknown.create alt.maybe failed", "group.unknown.create alt.waits",
	}, "\n"); got != want {
		t.Errorf("the journal has\n%s\nwant\n%s", got, want)
	}
}
