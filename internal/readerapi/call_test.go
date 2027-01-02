package readerapi

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/loginguard"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/storage"
	"github.com/isotopp/gonn/internal/userdb"
	"github.com/isotopp/gonn/internal/weblogin"
)

// What a later call gets from handle: the input, the reader's view and
// database, the client's address, and its errors in the common form. This
// test registers calls of its own, so it is inside the package.
func TestARegisteredCall(t *testing.T) {
	const account = "f6f2859421fa0b73e7ce6e4432b2e1af"
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(before)

	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		accounts := "users:\n  - {username: alice, account-id: " + account + ", groups: 'local.*,!local.hidden', verifier: '$argon2id$v=19$m=65536,t=3,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA'}\n"
		if err := os.WriteFile(filepath.Join(dir, reader.AccountsFile), []byte(accounts), 0o600); err != nil {
			t.Fatal(err)
		}
		settings := reader.Settings{}
		var err error
		if settings.Accounts, err = reader.ReadAccounts(dir); err != nil {
			t.Fatal(err)
		}
		if settings.Catalogue, err = groups.NewCatalogue([]groups.Group{{Name: "local.open"}, {Name: "local.hidden"}}); err != nil {
			t.Fatal(err)
		}
		users := userdb.Open(filepath.Join(dir, "users"))
		defer users.Close()
		core := reader.New(reader.Options{Storage: storage.Fixed(storage.Configuration{}, nil, nil)}, settings)
		s := New(Options{Readers: core, Users: users, Logins: weblogin.New(loginguard.New(loginguard.Options{}, nil, nil), nil)}).(*service)

		type input struct {
			Word string `json:"word"`
		}
		handle(s, "PUT /groups/{group}", func(_ *service, c *call, in input) (map[string]string, error) {
			if _, ok := c.View.Group(c.PathValue("group")); !ok {
				return nil, errNotFound
			}
			if _, err := c.DB.Settings(c.Context()); err != nil {
				return nil, err
			}
			return map[string]string{"word": in.Word, "client": c.Client.String(), "user": c.Identity.Username()}, nil
		})
		results := map[string]error{
			"nothing": nil, "article": fmt.Errorf("read: %w", reader.ErrNoArticle), "broken": errors.New("disk on fire"),
			"removed": userdb.ErrNoDatabase, "stopping": userdb.ErrClosed, "known": fmt.Errorf("%w: cause", userdb.ErrFailed),
		}
		handle(s, "POST /results/{name}", func(_ *service, c *call, _ none) (nothing, error) { return nothing{}, results[c.PathValue("name")] })

		// The fixed session spares the password hash.
		db, err := users.Borrow(t.Context(), account)
		if err != nil {
			t.Fatal(err)
		}
		// PasswordMark is the SHA-256 of the verifier, in hexadecimal.
		mark := fmt.Sprintf("%x", sha256.Sum256([]byte(settings.Accounts["alice"].Verifier)))
		if err := db.AddSession(t.Context(), sha256.Sum256(make([]byte, secretSize)), mark); err != nil {
			t.Fatal(err)
		}
		db.Return()
		do := func(method, path string, body io.Reader) (int, string) {
			r := httptest.NewRequestWithContext(t.Context(), method, "https://news.example"+Prefix+path, body)
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Cookie", cookieName+"="+account+"."+strings.Repeat("A", 43))
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			return w.Code, strings.TrimSpace(w.Body.String())
		}
		expect := func(method, path, body string, status int, want string) {
			t.Helper()
			if got, reply := do(method, path, strings.NewReader(body)); got != status || !strings.Contains(reply, want) {
				t.Errorf("%s %s = %d %s; want %d %s", method, path, got, reply, status, want)
			}
		}
		expect("PUT", "groups/local.open", `{"word":"Ä"}`, 200, `{"client":"192.0.2.1","user":"alice","word":"Ä"}`)
		expect("PUT", "groups/local.open", `{"words":1}`, 400, `"code":"bad_request"`)
		_, hidden := do("PUT", "groups/local.hidden", strings.NewReader("{}"))
		_, unknown := do("PUT", "groups/local.unknown", strings.NewReader("{}"))
		if hidden != unknown || !strings.Contains(hidden, "not_found") {
			t.Errorf("a hidden group got %s, an unknown one %s", hidden, unknown)
		}
		expect("POST", "results/nothing", "", 204, "")
		expect("POST", "results/article", "", 404, `"code":"not_found"`)
		expect("POST", "results/removed", "", 401, `"code":"no_session"`)
		expect("POST", "results/stopping", "", 503, `"code":"unavailable"`)
		expect("POST", "results/known", "", 500, `"code":"internal"`)
		if log.Len() > 0 {
			t.Errorf("errors that are no fault of gonn, or already logged, are in the log:\n%s", &log)
		}
		if _, reply := do("POST", "results/broken", nil); strings.Contains(reply, "fire") || !strings.Contains(log.String(), "disk on fire") {
			t.Errorf("the cause of an error belongs in the log only: %s\n%s", reply, &log)
		}

		// A body that arrives slowly does not hold the database, which is
		// closed as unused and opened again for the call.
		body, upload := io.Pipe()
		done := make(chan string)
		go func() {
			_, reply := do("PUT", "groups/local.open", body)
			done <- reply
		}()
		time.Sleep(11 * time.Minute)
		if _, err := os.Stat(filepath.Join(dir, "users", account+".sqlite-wal")); !os.IsNotExist(err) {
			t.Errorf("the database is open while the body arrives: %v", err)
		}
		_, _ = io.WriteString(upload, `{"word":"late"}`)
		_ = upload.Close()
		if reply := <-done; !strings.Contains(reply, `"word":"late"`) {
			t.Errorf("the slow request got %s", reply)
		}
	})
}
