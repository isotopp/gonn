package nntp

import (
	"encoding/json"
	"strings"
	"testing"
)

// reader list carries each reader's name, whether it may log in, and its
// group patterns, sorted by name, and the patterns of the groups it
// moderates; the text leaves those out if there are none. Neither form holds a verifier, an
// account ID or a password (US-09).
func TestReaderList(t *testing.T) {
	site := t.TempDir()
	if got, _ := json.Marshal(ReaderAccounts{}.List()); string(got) != `{"readers":[]}` {
		t.Errorf("empty reader list JSON = %s", got)
	}
	accounts := ReaderAccounts{}
	for _, change := range []struct {
		action string
		args   []string
	}{
		{"user.add", []string{"bob", "local.*,!local.review", "bob-fixture-password"}},
		{"user.add", []string{"alice", "", "alice-fixture-password"}},
		{"user.disable", []string{"bob"}},
		{"user.add", []string{"carol", "local.*", "local.review", "carol-fixture-password"}},
	} {
		next, err := accounts.Change(site, change.action, change.args)
		if err != nil {
			t.Fatal(err)
		}
		accounts = next
	}
	data, err := json.Marshal(accounts.List())
	if err != nil {
		t.Fatal(err)
	}
	want := `{"readers":[{"username":"alice","enabled":true,"groups":"","moderates":""},{"username":"bob","enabled":false,"groups":"local.*,!local.review","moderates":""},` +
		`{"username":"carol","enabled":true,"groups":"local.*","moderates":"local.review"}]}`
	if string(data) != want {
		t.Errorf("reader list JSON = %s\nwant %s", data, want)
	}
	var decoded ReaderList
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	text := decoded.Text()
	if text != "alice\tenabled\t\nbob\tdisabled\tlocal.*,!local.review\ncarol\tenabled\tlocal.*\tmoderates=local.review\n" {
		t.Errorf("reader list text = %q", text)
	}
	for name, account := range accounts {
		for _, secret := range []string{account.Verifier, account.AccountID, name + "-fixture-password"} {
			if strings.Contains(string(data), secret) || strings.Contains(text, secret) {
				t.Errorf("reader list shows a secret of %s: %q", name, secret)
			}
		}
	}
}
