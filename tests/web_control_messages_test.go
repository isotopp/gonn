package tests

import (
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// openWebAdmin turns the web admin interface of the site on, and logs in there with a
// new account with full access.
func (s *controlSite) openWebAdmin() *adminBrowser {
	s.t.Helper()
	s.command("config", "set", "web.address", "127.0.0.1:0")
	s.command("config", "set", "web.enabled", "true")
	s.command("config", "set", "web.admin", "true")
	secret := filepath.Join(s.t.TempDir(), "admin-password")
	writeFile(s.t, secret, "admin-secret\n")
	s.command("admin", "add", "kris", "--password-file", secret)
	transport := &http.Transport{TLSClientConfig: transitTestCertificate(s.t, s.site), DisableKeepAlives: true}
	browser := &adminBrowser{t: s.t, client: &http.Client{Transport: transport, Timeout: daemonGuard()},
		base: "https://" + transitTestAddress(s.t, s.command("stats"), "management HTTPS")}
	script := regexp.MustCompile(`src="/admin/v1/assets/([^"]+)\.js"`).FindStringSubmatch(browser.call(http.StatusOK, "GET", "/admin/", ""))
	if script == nil {
		s.t.Fatal("the page has no script")
	}
	browser.build = script[1]
	browser.call(http.StatusOK, "POST", "/admin/api/session", `{"name":"kris","password":"admin-secret"}`)
	return browser
}

// From a peer's newgroup to the group: the message waits, the web shows it whole with
// what it would change, and an approval there makes the group. Three decisions of which
// the command took one before, and a message that is ignored.
func TestControlMessagesOnTheWeb(t *testing.T) {
	t.Parallel()
	s := startControlSite(t, nil)
	kris := s.openWebAdmin()
	conn, reader := dialIHAVEPeer(t, s.binary, s.site)
	defer conn.Close()
	offer := func(id, control, extra, body string) {
		t.Helper()
		offerArticle(t, conn, reader, id, ihaveArticle(id, "local.admin", time.Now(), "Approved: admin@example.net\r\nControl: "+control+"\r\n"+extra, body), 235)
	}
	const first = "<first/'$x@example.net>"
	offer(first, "newgroup local.first moderated", "Sender: =?UTF-8?Q?=E2=80=AEAdmin=0A<b>?= <x@example.net>\r\n",
		"For your newsgroups file:\r\nlocal.first\tThe <b>first</b> group (Moderated)\r\n\r\nPlease \u202Eapprove\u202C it.\r\n")
	for _, name := range []string{"second", "third", "fourth", "fifth"} {
		offer("<"+name+"@example.net>", "newgroup local."+name, "", "text\r\n")
	}

	const calls = "/admin/api/control-messages"
	list := func() map[string]string {
		t.Helper()
		var list struct {
			Count    int
			Messages []struct {
				Mark  string
				State struct {
					ID string `json:"message_id"`
				}
			}
		}
		if err := json.Unmarshal([]byte(kris.call(http.StatusOK, "GET", calls, "")), &list); err != nil || list.Count != len(list.Messages) {
			t.Fatalf("the list %+v, %v", list, err)
		}
		marks := map[string]string{}
		for _, message := range list.Messages {
			marks[message.State.ID] = message.Mark
		}
		return marks
	}
	decide := func(what string, marks map[string]string, names ...string) string {
		t.Helper()
		var messages []map[string]string
		for _, id := range names {
			messages = append(messages, map[string]string{"message_id": id, "mark": marks[id]})
		}
		body, err := json.Marshal(map[string]any{"messages": messages})
		if err != nil {
			t.Fatal(err)
		}
		var answer struct {
			Results []struct{ Result string }
		}
		if err := json.Unmarshal([]byte(kris.call(http.StatusOK, "POST", calls+"/"+what, string(body))), &answer); err != nil {
			t.Fatal(err)
		}
		var results []string
		for _, result := range answer.Results {
			results = append(results, result.Result)
		}
		return strings.Join(results, " ")
	}

	marks := list()
	if len(marks) != 5 {
		t.Fatalf("%d messages wait: %v", len(marks), marks)
	}
	var shown struct {
		Mark  string
		State struct {
			Sender string
			Effect struct {
				Kind  string
				After struct {
					Name, Description string
					Moderated         bool
				}
			}
			Signature struct{ State string }
		}
		Article struct{ Text string }
	}
	text := kris.call(http.StatusOK, "GET", calls+"/"+url.PathEscape(first), "")
	if err := json.Unmarshal([]byte(text), &shown); err != nil {
		t.Fatal(err)
	}
	after := shown.State.Effect.After
	if shown.Mark != marks[first] || shown.State.Effect.Kind != "add" || after.Name != "local.first" || !after.Moderated ||
		after.Description != "The <b>first</b> group" || shown.State.Signature.State == "good signature" ||
		!strings.Contains(shown.Article.Text, "Please [U+202E]approve[U+202C] it.") || strings.ContainsAny(shown.State.Sender, "\u202E\n") {
		t.Errorf("the message is %s", text)
	}

	s.command("group", "control", "ignore", "<third@example.net>")
	if got := decide("approve", marks, first, "<third@example.net>", "<second@example.net>"); got != "done changed done" {
		t.Errorf("three decisions: %s", got)
	}
	if got := decide("ignore", marks, "<fourth@example.net>"); got != "done" {
		t.Errorf("ignoring: %s", got)
	}
	groups := s.command("group", "list")
	for name, want := range map[string]bool{"first": true, "second": true, "third": false, "fourth": false, "fifth": false} {
		if strings.Contains(groups, "local."+name+"\t") != want {
			t.Errorf("local.%s is carried: %v; the groups are\n%s", name, !want, groups)
		}
	}
	if left := list(); len(left) != 1 || left["<fifth@example.net>"] == "" {
		t.Errorf("still waiting: %v", left)
	}
	for id, action := range map[string]string{first: "controlmsg.approve", "<fourth@example.net>": "controlmsg.ignore"} {
		var journal struct {
			Entries []struct{ By, Action string }
		}
		answer := kris.call(http.StatusOK, "GET", "/admin/api/journal?about="+url.QueryEscape(id), "")
		if err := json.Unmarshal([]byte(answer), &journal); err != nil || len(journal.Entries) != 1 || journal.Entries[0].Action != action || !strings.Contains(journal.Entries[0].By, "kris") {
			t.Errorf("the journal about %s: %s, %v", id, answer, err)
		}
	}
	sendNNTPCommand(t, conn, reader, "QUIT", 205)
}
