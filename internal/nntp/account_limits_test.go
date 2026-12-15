package nntp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gonn/internal/postlimit"
)

// limitedAccounts is a site directory with one account, alice.
func limitedAccounts(t *testing.T) (site string, change func(args ...string) error, accounts func() ReaderAccounts) {
	t.Helper()
	site = t.TempDir()
	current, err := ReaderAccounts{}.Change(site, "user.add", []string{"alice", "local.*", "alice-fixture-password"})
	if err != nil {
		t.Fatal(err)
	}
	return site, func(args ...string) error {
		next, err := current.Change(site, "user.limit", args)
		if err == nil {
			current = next
		}
		return err
	}, func() ReaderAccounts { return current }
}

// user.limit sets each of an account's own limits, keeps the one it is not
// given, and goes back to the site's. readers.yaml holds only own values,
// 0 included.
func TestReaderLimit(t *testing.T) {
	t.Parallel()
	site, change, accounts := limitedAccounts(t)
	siteLimits := postlimit.Limits{Posts: 60, Moderated: 10}
	id := accounts()["alice"].AccountID
	for _, step := range []struct {
		posts, moderated string
		want             postlimit.Limits
		text             string
		json             string
	}{
		{"100", "", postlimit.Limits{Posts: 100, Moderated: 10}, "\tposts-per-hour=100", `,"posts_per_hour":100`},
		{"", "0", postlimit.Limits{Posts: 100, Moderated: 0}, "\tposts-per-hour=100\tmoderated-posts-per-hour=0",
			`,"posts_per_hour":100,"moderated_posts_per_hour":0`},
		{"5", "2", postlimit.Limits{Posts: 5, Moderated: 2}, "\tposts-per-hour=5\tmoderated-posts-per-hour=2",
			`,"posts_per_hour":5,"moderated_posts_per_hour":2`},
		{SiteLimit, SiteLimit, siteLimits, "", ""},
	} {
		if err := change("alice", step.posts, step.moderated); err != nil {
			t.Fatalf("limit %q %q: %v", step.posts, step.moderated, err)
		}
		saved, err := ReadReaderAccounts(site)
		if err != nil {
			t.Fatal(err)
		}
		for from, list := range map[string]ReaderAccounts{"active": accounts(), "saved": saved} {
			if got := list["alice"].postLimits(siteLimits); got != step.want {
				t.Errorf("limit %q %q: %s limits %+v; want %+v", step.posts, step.moderated, from, got, step.want)
			}
			if text, want := list.List().Text(), "alice\tenabled\tlocal.*"+step.text+"\n"; text != want {
				t.Errorf("reader list = %q; want %q", text, want)
			}
			data, err := json.Marshal(list.List())
			if want := `{"readers":[{"username":"alice","enabled":true,"groups":"local.*","moderates":""` + step.json + `}]}`; err != nil || string(data) != want {
				t.Errorf("reader list JSON = %s, %v; want %s", data, err, want)
			}
		}
	}
	if accounts()["alice"].AccountID != id {
		t.Error("a changed limit changed the account ID")
	}
	if data, err := os.ReadFile(filepath.Join(site, ReaderAccountsFile)); err != nil || strings.Contains(string(data), "per-hour") {
		t.Errorf("readers.yaml after a reset = %s, %v; want no limits", data, err)
	}
}

func TestReaderLimitRefusesBadValues(t *testing.T) {
	t.Parallel()
	site, change, _ := limitedAccounts(t)
	before, err := os.ReadFile(filepath.Join(site, ReaderAccountsFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"alice"}, {"alice", "5"}, {"nobody", "5", ""}, {"alice", "-1", ""}, {"alice", "", "many"}, {"alice", "5", "1.5"},
	} {
		if err := change(args...); err == nil {
			t.Errorf("limit %q accepted", args)
		}
	}
	after, err := os.ReadFile(filepath.Join(site, ReaderAccountsFile))
	if err != nil || string(after) != string(before) {
		t.Fatalf("a refused limit changed readers.yaml: %v", err)
	}
	for _, field := range []string{"posts-per-hour", "moderated-posts-per-hour"} {
		invalid := strings.Replace(string(before), "    groups:", "    "+field+": -1\n    groups:", 1)
		if err := os.WriteFile(filepath.Join(site, ReaderAccountsFile), []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadReaderAccounts(site); err == nil || !strings.Contains(err.Error(), `reader "alice" has an invalid post limit`) {
			t.Errorf("%s -1 read with %v; want the reader named", field, err)
		}
	}
}
