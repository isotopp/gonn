package tests

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The storage on the way that a browser takes: an empty metabuf, a buffer and a rule for
// it, applied, up to an article in the buffer; a disk that is too small, with nothing
// changed; and a drain, first with a full disk, that the list of jobs has.
func TestWebStorage(t *testing.T) {
	t.Parallel()
	binary, site := buildFaultsTestBinary(t), shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	defer startControlTestDaemon(t, binary, site)()
	gonn := func(args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, site, true, args...)
	}
	configureIHAVEPeer(t, binary, site)
	gonn("group", "add", "local.carried")
	secret := filepath.Join(t.TempDir(), "password")
	writeFile(t, secret, "admin-secret\n")
	gonn("admin", "add", "kris", "--password-file", secret)
	gonn("config", "set", "web.address", "127.0.0.1:0")
	gonn("config", "set", "web.admin", "true")
	gonn("config", "set", "web.enabled", "true")
	kris := &adminBrowser{
		t: t, base: "https://" + transitTestAddress(t, gonn("stats"), "management HTTPS"),
		client: &http.Client{Transport: &http.Transport{TLSClientConfig: transitTestCertificate(t, site), DisableKeepAlives: true}, Timeout: daemonGuard()},
	}
	kris.build = regexp.MustCompile(`src="/admin/v1/assets/([^"]+)\.js"`).FindStringSubmatch(kris.call(http.StatusOK, "GET", "/admin/", ""))[1]
	kris.call(http.StatusOK, "POST", "/admin/api/session", `{"name":"kris","password":"admin-secret"}`)

	const api = "/admin/api/storage"
	read := func(path string, into any) {
		t.Helper()
		if err := json.Unmarshal([]byte(kris.call(http.StatusOK, "GET", path, "")), into); err != nil {
			t.Fatal(err)
		}
	}
	add := func(method, path, body string) {
		t.Helper()
		kris.call(http.StatusOK, method, api+path, body, "Gonn-Mark: none")
	}
	type job struct {
		ID      json.Number
		Kind    string
		About   []string
		State   string
		Failure struct{ Code, Text string }
		Answer  struct{ Text string }
	}
	start := func(path, body string, headers ...string) (started job) {
		t.Helper()
		if err := json.Unmarshal([]byte(kris.call(http.StatusOK, "POST", api+path, body, headers...)), &started); err != nil {
			t.Fatal(err)
		}
		return started
	}
	wait := func(started job) (ended job) {
		t.Helper()
		waitUntil(t, "the end of "+started.Kind, func() (bool, any) {
			ended = job{}
			read("/admin/api/jobs/"+started.ID.String(), &ended)
			return ended.State != "running", ended
		})
		return ended
	}
	type plan struct {
		Shown         string
		Bytes         int64
		FreeBytes     int64    `json:"free_bytes"`
		KeepFreeBytes int64    `json:"keep_free_bytes"`
		MakesMetabufs []string `json:"makes_metabufs"`
		Refusal       string
	}
	look := func() (now plan) {
		t.Helper()
		read(api+"/plan", &now)
		return now
	}
	apply := func(shown string) job {
		t.Helper()
		return wait(start("/apply", `{"shown":"`+shown+`"}`))
	}

	add("POST", "/metabufs/local", "{}")
	before := look()
	// The calls after it show that the daemon goes on.
	tooLong := kris.call(http.StatusUnprocessableEntity, "POST", api+"/buffers/first", `{"size":"1.`+strings.Repeat("0", 1_000_001)+`M","metabuf":"local"}`, "Gonn-Mark: none")
	if !strings.Contains(tooLong, "invalid capacity") || len(tooLong) > 500 {
		t.Errorf("a very long size: %.500s", tooLong)
	}
	add("POST", "/buffers/first", `{"size":"64KiB","metabuf":"local"}`)
	add("PUT", "/rules/local", `{"groups":"local.*","to":"local"}`)

	setFaults(t, site, "space articles "+lowSpace)
	small := look()
	if small.Bytes != 64<<10 || small.FreeBytes != 100<<20 || small.KeepFreeBytes != 1<<30 || !strings.Contains(small.Refusal, "too little space") {
		t.Errorf("the plan for a small disk: %+v", small)
	}
	files := func() string {
		active, _ := os.ReadFile(filepath.Join(site, "storage.yaml"))
		staged, _ := os.ReadFile(filepath.Join(site, "storage-proposed.yaml"))
		buffers, _ := filepath.Glob(filepath.Join(site, "storage", "*cycbuff*"))
		return string(active) + string(staged) + strings.Join(buffers, " ")
	}
	was := files()
	if ended := apply(small.Shown); ended.State != "failed" || ended.Failure.Code != "refused" || !strings.Contains(ended.Failure.Text, "too little space") || files() != was {
		t.Errorf("a small disk: %+v\n%s", ended, files())
	}
	setFaults(t, site, "space articles "+plentySpace)
	if ended := apply(before.Shown); ended.State != "failed" || !strings.Contains(ended.Failure.Text, "changed meanwhile") || files() != was {
		t.Errorf("a plan from before the buffer: %+v", ended)
	}
	if ended := apply(look().Shown); ended.State != "done" {
		t.Fatalf("apply: %+v", ended)
	}
	configured := gonn("storage", "rule", "list")
	add("POST", "/metabufs/spare", "{}")
	kris.call(http.StatusOK, "POST", api+"/discard", `{"shown":"`+look().Shown+`"}`)
	if got := gonn("storage", "rule", "list"); got != configured || strings.Contains(got, "proposed") {
		t.Errorf("after the discard: %s", got)
	}

	// A sync round can have seen the low space. Then only a later one lets articles in.
	waitUntil(t, "admission state running", func() (bool, any) {
		line := statsLine(t, gonn("stats"), "admission")
		return isState(line, "running"), line
	})
	const id = "<web-storage@example.net>"
	conn, reader := dialIHAVEPeer(t, binary, site)
	offerArticle(t, conn, reader, id, ihaveArticle(id, "local.carried", time.Now(), "", "routed\r\n"), 235)
	conn.Close()
	if got := gonn("storage", "buffer", "list", "first"); !strings.Contains(got, id) {
		t.Fatalf("the article is not in the new buffer:\n%s", got)
	}

	var buffer struct{ Mark string }
	read(api+"/buffers/first", &buffer)
	setFaults(t, site, "write articles ENOSPC")
	drain := start("/buffers/first/drain", "{}", "Gonn-Mark: "+buffer.Mark)
	var list struct{ Jobs []job } // What a page that is loaded again asks for.
	read("/admin/api/jobs", &list)
	if len(list.Jobs) == 0 || list.Jobs[0].ID != drain.ID || list.Jobs[0].Kind != "storage.buffer.drain" || list.Jobs[0].About[0] != "first" {
		t.Errorf("the jobs after the start of a drain: %+v", list)
	}
	if ended := wait(drain); ended.State != "failed" || !strings.Contains(ended.Failure.Text, "so drain it again (the disk is full)") {
		t.Errorf("a drain with a full disk: %+v", ended)
	}
	setFaults(t, site, "space articles "+plentySpace)
	waitUntil(t, "the end of a drain", func() (bool, any) {
		ended := wait(start("/buffers/first/drain", "{}", "Gonn-Mark: "+buffer.Mark))
		return ended.State == "done", ended
	})
	if got := gonn("storage", "buffer", "list", "first"); strings.Contains(got, id) {
		t.Errorf("after the drain:\n%s", got)
	}
}
