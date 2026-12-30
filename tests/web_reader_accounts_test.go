package tests

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// An account from its making to its end in the admin app: each call does what its command
// does, and is in the journal under the name of the admin. The passwords are nowhere.
func TestWebReaderAccounts(t *testing.T) {
	t.Parallel()
	s := newSyncRoundSite(t)
	s.control("group", "add", "local.other")
	s.control("group", "add", "local.review", "--moderated")
	s.offerWebReaders()
	s.control("config", "set", "web.admin", "true")
	file := filepath.Join(t.TempDir(), "password")
	writeFile(t, file, "admin-secret\n")
	s.control("admin", "add", "kris", "--password-file", file)

	device := s.webDevice()
	kris := &adminBrowser{t: t, client: device.client, base: strings.TrimSuffix(device.base, "/readers/api/v1/")}
	kris.build = regexp.MustCompile(`src="/admin/v1/assets/([^"]+)\.js"`).FindStringSubmatch(kris.call(http.StatusOK, "GET", "/admin/", ""))[1]
	kris.call(http.StatusOK, "POST", "/admin/api/session", `{"name":"kris","password":"admin-secret"}`)

	// A name may have what an address has another meaning for.
	const name, address = "al/ice%41?", "/admin/api/reader-accounts/al%2Fice%2541%3F"
	const first, second = "First-made-up-0001", "Second-made-up-0002"
	type state struct {
		Username, Groups, Moderates string
		Enabled                     bool
		Posts                       *int `json:"posts_per_hour"`
		Moderated                   *int `json:"moderated_posts_per_hour"`
	}
	var answers strings.Builder
	look := func() state {
		t.Helper()
		var got struct {
			Mark  string
			State state
		}
		answer := kris.call(http.StatusOK, "GET", address, "")
		answers.WriteString(answer)
		if err := json.Unmarshal([]byte(answer), &got); err != nil {
			t.Fatal(err)
		}
		kris.mark = got.Mark
		return got.State
	}
	change := func(method, path, body string, want state) {
		t.Helper()
		kris.call(http.StatusOK, method, address+path, body)
		want.Username = name
		if got := look(); !reflect.DeepEqual(got, want) {
			t.Errorf("after %s %s the account is %+v; want %+v", method, path, got, want)
		}
	}

	kris.mark = "none"
	change("POST", "", `{"groups":"local.carried","password":"`+first+`"}`, state{Groups: "local.carried", Enabled: true})
	conn, news := connectReaderFixture(t, s.site, s.readerAddress("implicit TLS"), false)
	defer conn.Close()
	readerFixtureAuth(t, conn, news, name, first, 281)
	sendNNTPCommand(t, conn, news, "GROUP local.carried", 211)
	sendNNTPCommand(t, conn, news, "GROUP local.other", 411)

	five, none := 5, 0
	change("POST", "/groups", `{"groups":"local.*"}`, state{Groups: "local.*", Enabled: true})
	sendNNTPCommand(t, conn, news, "GROUP local.other", 211)
	change("POST", "/moderates", `{"moderates":"local.review"}`, state{Groups: "local.*", Moderates: "local.review", Enabled: true})
	change("POST", "/limits", `{"posts":"5","moderated_posts":"0"}`, state{Groups: "local.*", Moderates: "local.review", Enabled: true, Posts: &five, Moderated: &none})
	change("POST", "/limits", `{"moderated_posts":"site"}`, state{Groups: "local.*", Moderates: "local.review", Enabled: true, Posts: &five})
	if got := kris.call(http.StatusUnprocessableEntity, "POST", address+"/limits", `{"posts":"-1"}`); !strings.Contains(got, "a post limit must be a positive integer") {
		t.Errorf("a wrong limit: %s", got)
	}

	// Another password ends the sessions that began with the one before.
	login := func(want int, password string) {
		t.Helper()
		device.call(want, "POST", "session", `{"username":"`+name+`","password":"`+password+`"}`)
	}
	present := state{Groups: "local.*", Moderates: "local.review", Enabled: true, Posts: &five}
	login(http.StatusOK, first)
	change("POST", "/password", `{"password":"`+second+`"}`, present)
	device.call(http.StatusUnauthorized, "GET", "session", "")
	sendNNTPCommand(t, conn, news, "GROUP local.other", 480)
	expectClosed(t, news, "a session with the old password")
	login(http.StatusUnauthorized, first)
	login(http.StatusOK, second)

	// So does disabling, for good.
	conn, news = connectReaderFixture(t, s.site, s.readerAddress("implicit TLS"), false)
	defer conn.Close()
	readerFixtureAuth(t, conn, news, name, second, 281)
	present.Enabled = false
	change("POST", "/disable", `{}`, present)
	sendNNTPCommand(t, conn, news, "GROUP local.other", 480)
	expectClosed(t, news, "a session of a disabled account")
	device.call(http.StatusUnauthorized, "GET", "session", "")
	present.Enabled = true
	change("POST", "/enable", `{}`, present)
	device.call(http.StatusUnauthorized, "GET", "session", "")
	login(http.StatusOK, second)

	list := kris.call(http.StatusOK, "GET", "/admin/api/reader-accounts?filter=ice", "")
	if !strings.Contains(list, `"username":"`+name+`"`) || !strings.Contains(list, `"site_limits":{"posts_per_hour":60,"moderated_posts_per_hour":10}`) {
		t.Errorf("the list: %s", list)
	}
	answers.WriteString(list)
	accounts, err := os.ReadFile(filepath.Join(s.site, "nnrp", "readers.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	stored := regexp.MustCompile(`(?m)^\s*(?:- )?(?:verifier|account-id|login-mark): (\S+)$`).FindAllStringSubmatch(string(accounts), -1)
	if len(stored) != 5 {
		t.Fatalf("readers.yaml has %d verifiers and marks; want 5", len(stored))
	}
	for _, one := range stored {
		if strings.Contains(answers.String(), one[1]) {
			t.Errorf("the app got %s", one[0])
		}
	}

	kris.call(http.StatusOK, "DELETE", address, "")
	device.call(http.StatusUnauthorized, "GET", "session", "")
	if got := kris.call(http.StatusConflict, "DELETE", address, ""); !strings.Contains(got, `"present":{"mark":"none","state":null}`) {
		t.Errorf("a second removal: %s", got)
	}

	var journal struct {
		Entries []struct {
			By, Action, Details, Error string
			About                      []string
		}
	}
	entries := s.control("admin", "log", "--about", name, "--output", "json")
	if err := json.Unmarshal([]byte(entries), &journal); err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, entry := range journal.Entries {
		if entry.By != "kris" || len(entry.About) != 1 {
			t.Errorf("an entry: %+v", entry)
		}
		actions = append(actions, entry.Action)
	}
	if got, want := strings.Join(actions, " "), "user.remove user.enable user.disable user.rotate user.limit user.limit user.limit user.moderates user.groups user.add"; got != want {
		t.Errorf("the journal has %s; want %s", got, want)
	}
	log := strings.Join(waitLogged(t, s.log, "action=user.", len(actions)), "\n")
	for place, text := range map[string]string{"the journal": entries, "the log": log + strings.Join(s.log.lines(), "\n"), "an answer": answers.String()} {
		if strings.Contains(text, first) || strings.Contains(text, second) {
			t.Errorf("%s has a password:\n%s", place, text)
		}
	}
	// Nor has any file, such as the database with the journal.
	if err := filepath.WalkDir(s.site, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() || strings.HasSuffix(path, ".cycbuff") {
			return err
		}
		data, err := os.ReadFile(path)
		if text := string(data); strings.Contains(text, first) || strings.Contains(text, second) {
			t.Errorf("%s has a password", path)
		}
		return err
	}); err != nil {
		t.Error(err)
	}
}
