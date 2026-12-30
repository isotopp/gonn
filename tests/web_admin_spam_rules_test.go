package tests

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A rule from the browser: from the check while somebody types to the first drop, with
// the counts, the place and the comments that a change keeps, an edit by hand, and the
// journal.
func TestWebAdminSpamRules(t *testing.T) {
	t.Parallel()
	binary, site := buildControlTestBinary(t), shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	defer startControlTestDaemon(t, binary, site)()
	configureIHAVEPeer(t, binary, site)
	gonn := func(args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, site, true, args...)
	}
	kris := openAdminApp(t, binary, site)
	gonn("group", "add", "local.carried")
	in, reader := dialIHAVEPeer(t, binary, site)
	defer in.Close()
	offer := func(name, body string) {
		t.Helper()
		id := "<" + name + "@example.net>"
		offerArticle(t, in, reader, id, ihaveArticle(id, "local.carried", time.Now(), "", body+"\r\n"), 235)
	}

	const rules = "/admin/api/spam/rules/"
	put := func(want int, name, body string) string {
		t.Helper()
		return kris.call(want, "PUT", rules+name, body)
	}
	look := func(name string) {
		t.Helper()
		var present struct{ Mark string }
		if err := json.Unmarshal([]byte(kris.call(http.StatusOK, "GET", rules+name, "")), &present); err != nil || present.Mark == "" {
			t.Fatal(present, err)
		}
		kris.mark = present.Mark
	}
	const casino, ours = `"field":"body","pattern":"casino","comment":"the casino people"`, `{"field":"body","pattern":"our own","action":"accept"}`
	kris.mark = "none"
	put(http.StatusOK, "casino", `{`+casino+`,"action":"report"}`)
	put(http.StatusOK, "ours", ours)
	put(http.StatusConflict, "ours", ours)
	offer("reported", "\U0001F3B0 Our CASINO")

	// The article is here now. A check of a rule, also a wrong one, changes nothing.
	for body, want := range map[string]string{
		`{"name":"a","field":"body","pattern":"casino","message_id":"<reported@example.net>"}`: `"place":{"start":7,"end":13}`,
		`{"name":"a","field":"body","pattern":"casino","message_id":"<other@example.net>"}`:    `is not here`,
		`{"name":"a","field":"body","pattern":"(casino"}`:                                      `"place":{"start":0,"end":1}`,
	} {
		if got := kris.call(http.StatusOK, "POST", rules+"check", body); !strings.Contains(got, want) {
			t.Errorf("%s: %s; want %s", body, got, want)
		}
	}

	// A try of another rule finds it as a job, and is not in the journal below.
	kris.call(http.StatusOK, "POST", rules+"try", `{"field":"from","pattern":"^poster","groups":"local.*","days":7}`)
	var try struct {
		State   string
		Results []struct {
			MessageID string `json:"message_id"`
		}
		Answer struct{ Articles, Found int }
	}
	for deadline := time.Now().Add(daemonGuard()); try.State != "done"; time.Sleep(20 * time.Millisecond) {
		if err := json.Unmarshal([]byte(kris.call(http.StatusOK, "GET", "/admin/api/jobs/1", "")), &try); err != nil || time.Now().After(deadline) {
			t.Fatalf("the try: %+v, %v", try, err)
		}
	}
	if len(try.Results) != 1 || try.Results[0].MessageID != "<reported@example.net>" || try.Answer.Articles != 1 || try.Answer.Found != 1 {
		t.Errorf("the try: %+v", try)
	}

	path := filepath.Join(site, "spam-rules.yaml")
	edit := func(old, new string) {
		t.Helper()
		text, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(text), old) {
			t.Fatalf("%v in\n%s", err, text)
		}
		writeFile(t, path, strings.Replace(string(text), old, new, 1))
	}
	edit("comment: the casino people", "comment: the casino people # ask Eve")
	look("casino")
	for _, change := range [][3]string{{"PUT", "casino", `{` + casino + `,"action":"accept"}`}, {"DELETE", "casino", ""}} {
		if got := kris.call(http.StatusUnprocessableEntity, change[0], rules+change[1], change[2]); !strings.Contains(got, "spam-rules.yaml has changes that are not loaded yet; run gonn reload, or undo them") {
			t.Errorf("%s after an edit by hand: %s", change[0], got)
		}
	}
	gonn("reload")

	// The first drop needs a yes to the size of the buffer.
	if got := put(http.StatusUnprocessableEntity, "casino", `{`+casino+`,"action":"drop"}`); !strings.Contains(got, "Make a buffer of 64 MiB on the disk for copies of dropped articles?") {
		t.Errorf("a drop without a yes: %s", got)
	}
	if _, err := os.Stat(filepath.Join(site, "storage", "spam.cycbuff")); !os.IsNotExist(err) {
		t.Errorf("the refused drop made the buffer: %v", err)
	}
	if got := kris.call(http.StatusOK, "GET", "/admin/api/spam/drop", ""); !strings.Contains(got, `"buffer_bytes":67108864`) {
		t.Errorf("what a drop asks: %s", got)
	}
	if got := put(http.StatusOK, "casino", `{`+casino+`,"action":"drop","buffer_bytes":67108864}`); !strings.Contains(got, "made buffer spam of 64 MiB") {
		t.Errorf("the first drop: %s", got)
	}
	if got := kris.call(http.StatusOK, "GET", "/admin/api/spam/drop", ""); !strings.Contains(got, `"question":""`) {
		t.Errorf("what a second drop asks: %s", got)
	}
	offer("dropped", "Our casino")
	if stats := gonn("stats"); !strings.Contains(stats, "articles spam: 1\n") {
		t.Errorf("the rule drops nothing:\n%s", stats)
	}

	// It is still the first, with its hits and the comment of the file.
	var list struct {
		Rules []struct {
			State struct{ Name, Action string }
			Now   struct{ Hits int }
		}
	}
	if err := json.Unmarshal([]byte(kris.call(http.StatusOK, "GET", "/admin/api/spam/rules", "")), &list); err != nil || len(list.Rules) != 2 ||
		list.Rules[0].State.Name != "casino" || list.Rules[0].State.Action != "drop" || list.Rules[0].Now.Hits != 2 {
		t.Errorf("the rules: %+v, %v", list, err)
	}
	if text, _ := os.ReadFile(path); !strings.Contains(string(text), "# ask Eve") {
		t.Errorf("the file:\n%s", text)
	}

	put(http.StatusConflict, "casino", `{`+casino+`,"action":"report"}`) // The page is from before.
	look("casino")
	if got := put(http.StatusUnprocessableEntity, "casino", `{"field":"body","pattern":"a(b","action":"report"}`); !strings.Contains(got, "missing closing )") {
		t.Errorf("a wrong pattern: %s", got)
	}
	kris.call(http.StatusOK, "DELETE", rules+"casino", "")
	if out := gonn("spam", "rule", "list"); strings.Contains(out, "casino") || !strings.Contains(out, "ours") {
		t.Errorf("the list:\n%s", out)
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
		result := ""
		if entry.Error != "" {
			result = " failed"
		}
		entered = append(entered, entry.Action+" "+strings.Join(entry.About, ",")+" "+entry.Details+result)
	}
	if got, want := strings.Join(entered, "\n"), strings.Join([]string{
		"spam.rule.remove casino ", `spam.rule.set casino pattern=a(b action=report comment="" failed`, "spam.drop casino action=drop", "spam.drop casino action=drop failed",
		"spam.rule.remove casino  failed", "spam.rule.set casino action=accept failed",
		`spam.rule.add ours field=body pattern="our own" action=accept`,
		`spam.rule.add casino field=body pattern=casino action=report comment="the casino people"`,
	}, "\n"); got != want {
		t.Errorf("the journal has\n%s\nwant\n%s", got, want)
	}
}
