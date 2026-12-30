package tests

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A check goes from report to drop and back in the browser, on a site without a buffer
// for the copies, and the articles of a peer are treated accordingly.
func TestWebAdminSpamChecks(t *testing.T) {
	t.Parallel()
	binary, site := buildControlTestBinary(t), shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	t.Cleanup(startControlTestDaemon(t, binary, site))
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
	kris := openAdminApp(t, binary, site)
	in, reader := dialIHAVEPeer(t, binary, site)
	defer in.Close()

	call := func(want int, method, path, body string) string {
		t.Helper()
		return kris.call(want, method, "/admin/api/"+path, body)
	}
	type settings struct {
		Mark  string
		State struct{ Values map[string]string }
	}
	load := func() (now settings) {
		t.Helper()
		if err := json.Unmarshal([]byte(call(200, "GET", "spam/settings", "")), &now); err != nil {
			t.Fatal(err)
		}
		kris.mark = now.Mark
		return now
	}
	set := func(name, value string) {
		t.Helper()
		load()
		call(200, "POST", "spam/settings/"+name, `{"value":"`+value+`"}`)
	}
	send := func(name, want string) {
		t.Helper()
		id := "<" + name + "@example.net>"
		offerArticle(t, in, reader, id, ihaveArticle(id, "local.carried,alt.a,alt.b", time.Now(), "", "fixture\r\n"), 235)
		var latest struct {
			Hits []struct {
				MessageID string `json:"message_id"`
				Result    string
			}
		}
		if err := json.Unmarshal([]byte(call(200, "GET", "spam/checks/crosspost/latest", "")), &latest); err != nil {
			t.Fatal(err)
		}
		if len(latest.Hits) == 0 || latest.Hits[0].MessageID != id || latest.Hits[0].Result != want {
			t.Errorf("%s: %+v; want %s", name, latest.Hits, want)
		}
	}

	set("spam.crosspost-limit", "2")
	send("reported", "accepted")
	for value, above := range map[int]int{1: 1, 2: 1, 3: 0} {
		if got := call(200, "GET", fmt.Sprintf("spam/settings/spam.crosspost-limit/limit?value=%d", value), ""); !strings.Contains(got, fmt.Sprintf(`"limit":2,"hits":1,"above":%d,`, above)) {
			t.Errorf("a limit of %d: %s", value, got)
		}
	}

	// Without a yes, nothing changes.
	buffer := filepath.Join(site, "storage", "spam.cycbuff")
	if got := call(200, "GET", "spam/drop", ""); !strings.Contains(got, `"question":"Make a buffer of 64 MiB on the disk for copies of dropped articles"`) {
		t.Errorf("the question: %s", got)
	}
	before := load()
	call(422, "POST", "spam/settings/spam.crosspost", `{"value":"drop"}`)
	if _, err := os.Stat(buffer); !os.IsNotExist(err) || load().Mark != before.Mark {
		t.Errorf("without a yes: %v, %+v", err, load())
	}
	var job struct {
		ID     int
		State  string
		Answer struct{ Text string }
	}
	answer := call(200, "POST", "spam/checks/crosspost/drop", "")
	for deadline := time.Now().Add(daemonGuard()); ; time.Sleep(10 * time.Millisecond) {
		if err := json.Unmarshal([]byte(answer), &job); err != nil {
			t.Fatal(err)
		}
		if job.State != "running" || time.Now().After(deadline) {
			break
		}
		answer = call(200, "GET", fmt.Sprintf("jobs/%d", job.ID), "")
	}
	if job.State != "done" {
		t.Fatalf("the job: %s", answer)
	}
	if _, err := os.Stat(buffer); err != nil {
		t.Error(err)
	}
	call(409, "POST", "spam/settings/spam.crosspost", `{"value":"off"}`) // The page of before.
	send("dropped", "dropped")
	if got := call(200, "GET", "spam/drop", ""); !strings.Contains(got, `"question":""`) {
		t.Errorf("the question with a buffer: %s", got)
	}

	var peer settings
	if err := json.Unmarshal([]byte(call(200, "GET", "peers/upstream", "")), &peer); err != nil {
		t.Fatal(err)
	}
	kris.mark = peer.Mark
	call(200, "POST", "peers/upstream/spam", `{"report_only":true}`)
	send("only-reported", "accepted")
	set("spam.crosspost", "report")
	set("spam.crosspost", "drop") // The buffer is there.
	set("spam.crosspost", "report")

	var log struct {
		Entries []struct {
			Action  string
			About   []string
			Details string
			Error   string
		}
	}
	if err := json.Unmarshal([]byte(controlTestCommand(t, binary, site, true, "admin", "log", "--by", "kris", "--output", "json")), &log); err != nil {
		t.Fatal(err)
	}
	var entered []string
	for _, entry := range log.Entries {
		entered = append(entered, fmt.Sprintf("%s %s %s %v", entry.Action, strings.Join(entry.About, ","), entry.Details, entry.Error != ""))
	}
	want := []string{
		"config.set spam.crosspost value=report false", "config.set spam.crosspost value=drop false", "config.set spam.crosspost value=report false",
		"peer.spam upstream spam-filter=report false", "spam.drop spam.crosspost value=drop false",
		"config.set spam.crosspost value=drop true", "config.set spam.crosspost-limit value=2 false",
	}
	if got := strings.Join(entered, "\n"); got != strings.Join(want, "\n") {
		t.Errorf("the journal:\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}
}
