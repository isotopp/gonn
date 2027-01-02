package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/reader"
)

// Who logs in and out on the web, whose sessions somebody ended, and who failed to log in
// are in the journal, but only for those who ask for it. A removed reader leaves nothing.
func TestTheJournalHasLogins(t *testing.T) {
	t.Parallel()
	binary, site := buildControlTestBinary(t), shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	process, stopped := startLoggedControlTestProcess(t, binary, site, &daemonLog{})
	secret := filepath.Join(t.TempDir(), "password")
	writeFile(t, secret, "fixture-reader\n")
	control := func(args ...string) string { t.Helper(); return controlTestCommand(t, binary, site, true, args...) }
	control("config", "set", "web.readers", "true")
	control("reader", "add", "alice", "--groups", "*", "--password-file", secret)
	kris := openAdminApp(t, binary, site)
	alice := &adminBrowser{t: t, client: kris.client, base: kris.base}
	logIn := func(want int, name, password string) {
		t.Helper()
		alice.cookie = ""
		alice.call(want, "POST", "/readers/api/v1/session", `{"username":"`+name+`","password":"`+password+`"}`)
	}
	logIn(200, "alice", "fixture-reader")
	alice.call(204, "DELETE", "/readers/api/v1/session", "")
	logIn(200, "alice", "fixture-reader")
	logIn(401, "alice", "typed-by-mistake")
	logIn(401, "typed-by-mistake", "fixture-reader")
	control("reader", "disable", "alice")
	kris.call(204, "DELETE", "/admin/api/session", "")

	listed := func(kind string) string {
		t.Helper()
		var lines []string
		for line := range strings.Lines(control("admin", "log", "--kind", kind)) {
			_, rest, _ := strings.Cut(line, "\t") // Without the time.
			before, _, _ := strings.Cut(rest, " until=")
			lines = append([]string{strings.TrimSuffix(before, "\n")}, lines...)
		}
		return strings.Join(lines, "\n")
	}
	want := `kris	login	kris	access=full session=12h0m0s service=admin address=127.0.0.1	done
reader alice	login	alice	session=720h0m0s service=web-reader address=127.0.0.1	done
reader alice	logout	alice	service=web-reader address=127.0.0.1	done
reader alice	login	alice	session=720h0m0s service=web-reader address=127.0.0.1	done
command	session.end	alice	service=web-reader count=1	done
kris	logout	kris	service=admin address=127.0.0.1	done`
	// They are written a moment after the reply.
	for deadline := time.Now().Add(10 * time.Second); listed("login") != want; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the logins are\n%s\nwant\n%s", listed("login"), want)
		}
	}
	if out := control("admin", "log"); strings.Contains(out, "\tlogin\t") {
		t.Errorf("the changes have logins:\n%s", out)
	}
	// An action of logins needs no kind, but one that is given counts.
	for action, count := range map[string]int{"login": 3, "logout": 2, "session.end": 1} {
		if out := control("admin", "log", "--action", action); strings.Count(out, "\t"+action+"\t") != count {
			t.Errorf("the entries with the action %s are\n%s", action, out)
		}
	}
	if out := control("admin", "log", "--action", "login", "--kind", "change"); out != "no entries\n" {
		t.Errorf("the changes with the action login are\n%s", out)
	}
	stopControlTestProcess(t, process, stopped) // It writes what is still in memory.
	stop := startControlTestDaemon(t, binary, site)
	defer func() { stop() }()
	if got, want := listed("failed-login"), "-\tlogin.failed\talice\tunknown-names=1 service=web-reader address=127.0.0.1 count=2"; got != want {
		t.Errorf("the failed logins are\n%s\nwant\n%s", got, want)
	}
	if out := control("admin", "log", "--action", "login.failed"); !strings.Contains(out, "\tlogin.failed\talice\t") {
		t.Errorf("the entries with the action login.failed are\n%s", out)
	}

	control("reader", "remove", "alice", "--yes")
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		out := listed("login") + "\n" + listed("failed-login")
		if !strings.Contains(out, "alice") && strings.Contains(out, "login.failed\t-\tunknown-names=1 service=web-reader count=2") && strings.Contains(out, "address=127.0.0.1") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("after the removal:\n%s", out)
		}
	}
	if out := control("admin", "log"); !strings.Contains(out, "\tuser.remove\talice\t") || strings.Contains(out, "typed-by-mistake") {
		t.Errorf("the changes are\n%s", out)
	}

	// The same for one who goes while gonn is stopped. But a file that is lost proves nothing.
	control("reader", "add", "bob", "--groups", "*", "--password-file", secret)
	alice.base = "https://" + transitTestAddress(t, control("stats"), "management HTTPS")
	logIn(200, "bob", "fixture-reader")
	logIn(401, "bob", "typed-by-mistake")
	file := filepath.Join(site, "nnrp", reader.AccountsFile)
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	stop()
	stop = startControlTestDaemon(t, binary, site)
	time.Sleep(200 * time.Millisecond)
	if login, failed := listed("login"), listed("failed-login"); !strings.Contains(login, "reader bob\tlogin\tbob") || !strings.Contains(failed, "login.failed\tbob") {
		t.Errorf("without the file:\n%s\n%s", login, failed)
	}
	writeFile(t, file, "users: []\n")
	stop()
	stop = startControlTestDaemon(t, binary, site)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		out := listed("login") + "\n" + listed("failed-login")
		if !strings.Contains(out, "bob") && strings.Contains(out, "kris\tlogin\tkris") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("after a start without the account:\n%s", out)
		}
	}
}
