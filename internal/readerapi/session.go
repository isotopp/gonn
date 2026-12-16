package readerapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"gonn/internal/reader"
	"gonn/internal/userdb"
)

const (
	// cookieName begins with __Secure-, so browsers take the cookie only
	// over HTTPS and nobody can plant one over plain HTTP.
	cookieName = "__Secure-gonn-session"
	// cookiePath covers the app and its interface, and not the peers' app.
	cookiePath = "/readers/"
	// secretSize is the size of a session's secret in bytes.
	secretSize = 32
	// maxLogin is the largest body of a login. A password has at most 1,024
	// bytes, and JSON may write each as six.
	maxLogin = 16 << 10
	// loginService names this interface in the lines of failed logins.
	loginService = "web-reader"
	// postIdentitySetting is the user's setting with the name and address
	// of posts.
	postIdentitySetting = "post-identity"
)

var errLoginFailed = &apiError{status: http.StatusUnauthorized, code: "login_failed", text: "Wrong user name or password."}

// sessionKey is the SHA-256 of a session's secret, under which the database
// keeps the session. Who reads the database cannot log in with it.
type sessionKey = [sha256.Size]byte

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// sessionInfo is the answer to a login and to GET /session.
type sessionInfo struct {
	Username string `json:"username"`
	// PostIdentity is null until the user has set an address.
	PostIdentity *postIdentity `json:"postIdentity"`
	// Motd is the message of the day, or null without one.
	Motd *string `json:"motd"`
}

// postIdentity is the name and address a user posts with.
type postIdentity struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

// logIn checks a password and starts a session with a new secret. A session
// the request came with does not matter.
func (s *service) logIn(w http.ResponseWriter, r *http.Request) (any, error) {
	var in credentials
	if err := readJSON(w, r, maxLogin, &in); err != nil {
		return nil, err
	}
	var identity reader.Identity
	if refusal := s.logins.Check(w, r, loginService, in.Username, func() (ok bool) {
		identity, ok = s.readers.Login(in.Username, in.Password)
		return ok
	}); refusal != nil {
		switch refusal.Status {
		case http.StatusUnauthorized:
			return nil, errLoginFailed
		case http.StatusTooManyRequests:
			return nil, &apiError{refusal.Status, "locked_out", "Too many failed logins from your address. Try again later.", refusal.RetryAfterSeconds()}
		}
		return nil, errUnavailable
	}

	ctx := r.Context()
	db, created, err := s.borrowForLogin(ctx, identity.AccountID())
	if err != nil {
		return nil, err
	}
	defer db.Return()
	// The account may have been removed since the password was checked, and
	// its database with it. Then this login made an empty one again.
	view, ok := s.readers.View(identity)
	if !ok {
		if created {
			_ = s.users.Remove(identity.AccountID())
		}
		return nil, errLoginFailed
	}
	secret := make([]byte, secretSize)
	_, _ = rand.Read(secret) // crypto/rand.Read does not fail.
	if err := db.AddSession(ctx, sha256.Sum256(secret), identity.PasswordMark()); err != nil {
		return nil, err
	}
	info, err := describeSession(ctx, view, identity, db)
	if err != nil {
		return nil, err
	}
	setCookie(w, identity.AccountID()+"."+base64.RawURLEncoding.EncodeToString(secret), userdb.SessionLifetime)
	return info, nil
}

// borrowForLogin borrows the database of an account, and says whether it
// was made just now.
func (s *service) borrowForLogin(ctx context.Context, accountID string) (db *userdb.DB, created bool, err error) {
	db, err = s.users.BorrowExisting(ctx, accountID)
	if errors.Is(err, userdb.ErrNoDatabase) {
		db, err = s.users.Borrow(ctx, accountID)
		created = true
	}
	return db, created, err
}

func (s *service) getSession(c *call, _ none) (any, error) {
	return describeSession(c.Context(), c.View, c.Identity, c.DB)
}

func describeSession(ctx context.Context, view *reader.View, identity reader.Identity, db *userdb.DB) (any, error) {
	settings, err := db.Settings(ctx)
	if err != nil {
		return nil, err
	}
	info := sessionInfo{Username: identity.Username()}
	var from postIdentity
	// The app may keep any JSON there; what is no identity counts as none.
	if json.Unmarshal(settings[postIdentitySetting], &from) == nil && from.Address != "" {
		info.PostIdentity = &from
	}
	if motd := view.Motd(); motd.IsSet() {
		text := motd.Text()
		info.Motd = &text
	}
	return info, nil
}

func (s *service) logOut(c *call, _ none) (any, error) {
	if err := c.DB.RemoveSession(c.Context(), c.session); err != nil {
		return nil, err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		setCookie(w, "", -time.Second)
		w.WriteHeader(http.StatusNoContent)
	}), nil
}

// resume finds the session of a request, and returns its database, which the
// caller gives back. It hashes no password. A cookie gonn did not make opens
// no other database and creates none.
func (s *service) resume(w http.ResponseWriter, r *http.Request) (reader.Identity, sessionKey, *userdb.DB, error) {
	fail := func(err error) (reader.Identity, sessionKey, *userdb.DB, error) {
		return reader.Identity{}, sessionKey{}, nil, err
	}
	// Browsers send one cookie of this name. A second one was set by
	// someone else, such as another host of the domain, perhaps to log the
	// reader in to an account that is not his.
	cookies := r.CookiesNamed(cookieName)
	if len(cookies) != 1 {
		return fail(errNoSession)
	}
	accountID, encoded, _ := strings.Cut(cookies[0].Value, ".")
	secret, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || len(secret) != secretSize {
		return fail(errNoSession)
	}
	key := sha256.Sum256(secret)
	ctx := r.Context()
	db, err := s.users.BorrowExisting(ctx, accountID)
	if err != nil {
		return fail(err)
	}
	passwordMark, renewed, err := db.UseSession(ctx, key)
	if err != nil {
		db.Return()
		if errors.Is(err, userdb.ErrNoSession) {
			err = errNoSession
		}
		return fail(err)
	}
	identity, ok := s.readers.Resume(accountID, passwordMark)
	if !ok {
		// The account is disabled or has another password. The session does
		// not come back when that is undone.
		_ = db.RemoveSession(ctx, key)
		db.Return()
		return fail(errNoSession)
	}
	if renewed {
		// The browser counts the time from the last Set-Cookie.
		setCookie(w, cookies[0].Value, userdb.SessionLifetime)
	}
	return identity, key, db, nil
}

// setCookie sets the session cookie for a time, or deletes it when the time
// is negative.
func setCookie(w http.ResponseWriter, value string, lifetime time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: value, Path: cookiePath, MaxAge: int(lifetime / time.Second),
		Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode,
	})
}
