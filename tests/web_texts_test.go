package tests

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/submission/submissiontest"
)

// The moderators list, the message of the day and the mail check in the browser, on a
// real daemon: an error in the middle of a list, changes by hand and by a command in
// between, and a mail server that refuses the login.
func TestTextsAndTheMailCheckInTheBrowser(t *testing.T) {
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
	b := openAdminBrowser(t, binary, site)
	const list, message, address = "/admin/api/moderators", "/admin/api/motd", "/admin/api/moderators/address"
	// see returns a text, and its mark is that of the next change.
	see := func(path string) (text string, unloaded bool) {
		t.Helper()
		var seen struct {
			Mark  string
			State struct {
				Text     string
				Unloaded bool
			}
		}
		if err := json.Unmarshal([]byte(b.call(http.StatusOK, "GET", path, "")), &seen); err != nil {
			t.Fatal(err)
		}
		b.mark = seen.Mark
		return seen.State.Text, seen.State.Unloaded
	}
	wants := func(got, want string) {
		t.Helper()
		if !strings.Contains(got, want) {
			t.Fatalf("%s; want %s", got, want)
		}
	}

	before, _ := see(list)
	wants(b.call(http.StatusUnprocessableEntity, "PUT", list, `{"text":"local.*:a@example.net\n# x\nno colon\n*:b@example.net\n"}`), `"line":3`)
	if text, _ := see(list); text != before {
		t.Fatalf("a refused list was saved: %q", text)
	}
	const edited = `"text":"local.*:news@example.net\n*:%s@example.org"`
	wants(b.call(http.StatusOK, "POST", address, `{"group":"local.a"}`), "local-a@moderators.isc.org")
	wants(b.call(http.StatusOK, "POST", address, `{"group":"local.a",`+edited+`}`), "news@example.net")
	b.call(http.StatusOK, "PUT", list, "{"+edited+"}")
	wants(b.call(http.StatusOK, "POST", address, `{"group":"local.a"}`), "news@example.net")

	// Somebody edits the file by hand. Nothing is saved over that, before a reload or after it.
	file := filepath.Join(site, "nnrp", "moderators")
	see(list)
	writeFile(t, file, "*:hand@example.net\n")
	wants(b.call(http.StatusConflict, "PUT", list, `{"text":"*:web@example.net"}`), `"unloaded":true`)
	if text, unloaded := see(list); !unloaded || strings.Contains(text, "hand@") {
		t.Fatalf("with an edited file: %q, %v", text, unloaded)
	}
	wants(b.call(http.StatusUnprocessableEntity, "PUT", list, `{"text":"*:web@example.net"}`), "not loaded yet")
	gonn("reload")
	wants(b.call(http.StatusConflict, "PUT", list, `{"text":"*:web@example.net"}`), "hand@example.net")
	see(list)
	b.call(http.StatusOK, "POST", list+"/clear", "{}")
	wants(gonn("moderators", "show"), "no moderators list is set")

	see(message)
	b.call(http.StatusOK, "PUT", message, `{"text":"Hello <b>all</b>"}`)
	if got := gonn("motd", "show"); got != "Hello <b>all</b>\n" {
		t.Fatalf("the message: %q", got)
	}
	wants(b.call(http.StatusConflict, "POST", message+"/clear", "{}"), "Hello")
	see(message)
	wants(b.call(http.StatusUnprocessableEntity, "PUT", message, `{"text":"a\nb\u0007"}`), `"line":2`)
	b.call(http.StatusOK, "POST", message+"/clear", "{}")

	mail := submissiontest.Start(t, submissiontest.Options{})
	const wrong = "wr0ng-mail-secret"
	secret := filepath.Join(site, "mail.password")
	writeFile(t, secret, wrong+"\n")
	chmod(t, secret, 0600)
	writeFile(t, filepath.Join(site, "mail-ca.pem"), string(submissiontest.CA()))
	for _, setting := range [][2]string{{"mail.username", submissiontest.Username}, {"mail.password-file", "mail.password"},
		{"mail.from", "news@site.example"}, {"mail.ca-file", "mail-ca.pem"}, {"mail.server", mail.Address}} {
		gonn("config", "set", setting[0], setting[1])
	}
	check := func(body string) string {
		t.Helper()
		var job struct{ ID int }
		if err := json.Unmarshal([]byte(b.call(http.StatusOK, "POST", "/admin/api/mail/check", body)), &job); err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(daemonGuard()); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if got := b.call(http.StatusOK, "GET", "/admin/api/jobs/"+strconv.Itoa(job.ID), ""); !strings.Contains(got, `"state":"running"`) {
				return got
			}
		}
		t.Fatal("the mail check does not end")
		return ""
	}
	failed := check(`{}`)
	wants(failed, `"failure":{"code":"refused","text":"log in to the mail server: the server replied 535 5.7.8"}`)
	writeFile(t, secret, submissiontest.Password+"\n")
	gonn("reload")
	wants(check(`{"to":"operator@example.net"}`), "the server took a test message to operator@example.net")
	if sent := mail.Messages(); len(sent) != 1 || sent[0].To != "operator@example.net" {
		t.Errorf("sent %q", sent)
	}
	for _, text := range []string{failed, strings.Join(log.lines(), "\n"), gonn("admin", "log")} {
		if strings.Contains(text, wrong) || strings.Contains(text, submissiontest.Password) {
			t.Errorf("this has the mail password:\n%s", text)
		}
	}
}
