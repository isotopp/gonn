package readerapi_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gonn/internal/articles"
	"gonn/internal/groups"
	"gonn/internal/moderators"
	"gonn/internal/reader"
	"gonn/internal/readerapi"
	"gonn/internal/submission"
	"gonn/internal/userdb"
)

const (
	groupsPath        = readerapi.Prefix + "groups"
	subscriptionsPath = readerapi.Prefix + "subscriptions"
)

// watermarks is an article store that knows only the numbers of its groups.
// Any other call panics, so a test fails that reads an article for a count.
type watermarks map[string]articles.GroupWatermarks

func (w watermarks) GroupWatermarks(_ context.Context, group string) (articles.GroupWatermarks, error) {
	return w[group], nil
}
func (watermarks) GroupArticles(context.Context, string, int64, int64, int) ([]articles.GroupArticle, error) {
	panic("articles were read")
}
func (watermarks) PreviousGroupArticle(context.Context, string, int64) (articles.GroupArticle, bool, error) {
	panic("articles were read")
}
func (watermarks) GroupSummary(context.Context, string) (articles.GroupSummary, error) {
	panic("articles were counted")
}
func (watermarks) IndexedArticle(context.Context, string) (articles.IndexedArticle, error) {
	panic("an article was read")
}

// carry sets the groups the site has.
func (a *api) carry(carried ...groups.Group) {
	a.t.Helper()
	catalogue, err := groups.NewCatalogue(carried)
	if err != nil {
		a.t.Fatal(err)
	}
	a.settings.Catalogue = catalogue
	a.core.Publish(a.settings)
}

// see sets the pattern of the groups alice may see.
func (a *api) see(pattern string) {
	a.t.Helper()
	text := fmt.Sprintf("users:\n  - {username: %s, account-id: %s, groups: %q, verifier: %q}\n", username, accountID, pattern, verifier)
	if err := os.WriteFile(filepath.Join(a.dir, reader.AccountsFile), []byte(text), 0o600); err != nil {
		a.t.Fatal(err)
	}
	accounts, err := reader.ReadAccounts(a.dir)
	if err != nil {
		a.t.Fatal(err)
	}
	a.settings.Accounts = accounts
	a.core.Publish(a.settings)
}

// session makes a session without a login, which would hash the password,
// and returns its Cookie header.
func (a *api) session() string {
	a.t.Helper()
	a.database(func(db *userdb.DB) error {
		// PasswordMark is the SHA-256 of the verifier, in hexadecimal.
		mark := fmt.Sprintf("%x", sha256.Sum256([]byte(verifier)))
		return db.AddSession(a.t.Context(), sha256.Sum256(make([]byte, 32)), mark)
	})
	return "Cookie: __Secure-gonn-session=" + accountID + "." + strings.Repeat("A", 43)
}

// database runs do with alice's database.
func (a *api) database(do func(*userdb.DB) error) {
	a.t.Helper()
	db, err := a.users.Borrow(a.t.Context(), accountID)
	if err != nil {
		a.t.Fatal(err)
	}
	defer db.Return()
	if err := do(db); err != nil {
		a.t.Fatal(err)
	}
}

// subscribed stores alice's list of groups.
func (a *api) subscribed(names ...string) {
	a.t.Helper()
	a.database(func(db *userdb.DB) error {
		present, err := db.Subscriptions(a.t.Context())
		if err != nil {
			return err
		}
		_, err = db.Subscribe(a.t.Context(), names, present.Version)
		return err
	})
}

// The example of GET /groups in docs/reference/reader-api.md.
const groupsExample = `{"version":"6a3932af790b41ba0d70070e9a43deef","groups":[` +
	`{"name":"local.talk","description":"Anything at all","posting":"open","unread":6},` +
	`{"name":"local.announce","description":"News of the site","posting":"moderated","unread":0}]}` + "\n"

// The example of GET /groups?all=1.
const allGroupsExample = `{"groups":[` +
	`{"name":"local.announce","description":"News of the site","posting":"moderated","subscribed":true},` +
	`{"name":"local.talk","description":"Anything at all","posting":"open","subscribed":true},` +
	`{"name":"local.test","description":"","posting":"open","subscribed":false}]}` + "\n"

// The subscribed groups come in the reader's order and all groups by name.
// Unread is what the numbers say: articles 10 to 20 without 1 to 12 and 15
// to 16, whether or not 18 exists.
func TestGroupsWithOrderPostingAndUnread(t *testing.T) {
	test(t, func(t *testing.T, a *api) {
		a.carry(groups.Group{Name: "local.test"}, groups.Group{Name: "local.talk", Description: "Anything at all"},
			groups.Group{Name: "local.announce", Description: "News of the site", Moderated: true},
			groups.Group{Name: "other.talk", Description: "Not for alice"})
		var err error
		if a.settings.Moderators, err = moderators.Parse([]byte("local.announce:mod@example.net\n")); err != nil {
			t.Fatal(err)
		}
		a.settings.Mail = submission.Settings{Address: "mail.example.net:25", From: "news@example.net"}
		a.core.Publish(a.settings)
		a.articles["local.talk"] = articles.GroupWatermarks{First: 10, High: 20}
		a.articles["local.announce"] = articles.GroupWatermarks{High: 7} // All its articles expired.
		cookie := a.session()

		if got := a.expect(200, "", "GET", groupsPath, "", cookie); !strings.HasSuffix(got.body, `"groups":[]}`+"\n") {
			t.Errorf("without a subscription: %s", got.body)
		}
		a.subscribed("local.talk", "local.announce")
		a.database(func(db *userdb.DB) error {
			return db.ChangeMarks(t.Context(), []userdb.Change{{
				Group: userdb.Group{Name: "local.talk", Low: 1, High: 20}, Read: []userdb.Range{{First: 1, Last: 12}, {First: 15, Last: 16}},
			}})
		})
		if got := a.expect(200, "", "GET", groupsPath, "", cookie); got.body != groupsExample {
			t.Errorf("GET /groups = %s; want %s", got.body, groupsExample)
		}
		if got := a.expect(200, "", "GET", groupsPath+"?all=1", "", cookie); got.body != allGroupsExample {
			t.Errorf("GET /groups?all=1 = %s; want %s", got.body, allGroupsExample)
		}
		for _, query := range []string{"?all=yes", "?all="} {
			a.expect(http.StatusBadRequest, "bad_request", "GET", groupsPath+query, "", cookie)
		}
		a.expect(http.StatusUnauthorized, "no_session", "GET", groupsPath, "")

		// Without mail, only the moderators can post there.
		a.settings.Mail = submission.Settings{}
		a.core.Publish(a.settings)
		if got := a.do("GET", groupsPath, "", cookie); !strings.Contains(got.body, `"posting":"closed"`) {
			t.Errorf("a moderated group on a site without mail: %s", got.body)
		}
	})
}
