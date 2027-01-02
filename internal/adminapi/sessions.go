package adminapi

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"sync"
	"time"

	"github.com/isotopp/gonn/internal/admins"
)

const (
	// cookieName begins with __Secure-, so browsers take the cookie only over
	// HTTPS and nobody can plant one over plain HTTP.
	cookieName = "__Secure-gonn-admin"
	// cookiePath covers the app and its calls, and not the other apps.
	cookiePath = "/admin/"
	// secretSize is the size of a session's secret in bytes.
	secretSize = 32

	// maxIdle is how long a session lasts without use, and maxAge how long in any
	// case.
	maxIdle = time.Hour
	maxAge  = 12 * time.Hour
	// maxSessions is how many an account has at most.
	maxSessions = 20
)

// sessionKey is the SHA-256 of a session's secret.
type sessionKey = [sha256.Size]byte

type session struct {
	identity    admins.Identity
	began, used time.Time
}

// sessions are the open ones, in memory only. Its lock is a leaf.
type sessions struct {
	accounts *admins.Registry

	mu sync.Mutex
	on bool
	// open has a session until it is asked for in vain, or until the next login.
	open map[sessionKey]*session
}

func (s *sessions) offer(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.on = on
	if !on {
		s.open = nil
	}
}

func (s *sessions) offered() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.on
}

// access requires the lock. It returns what the session may do now, and false if it
// is over.
func (s *sessions) access(one *session, now time.Time) (admins.Access, bool) {
	if now.Sub(one.used) >= maxIdle || now.Sub(one.began) >= maxAge {
		return "", false
	}
	return s.accounts.Access(one.identity)
}

// begin opens a session and returns its secret. If the account has too many then, its
// oldest ends. It returns an error if the interface was switched off or the account
// changed since the password was checked.
func (s *sessions) begin(identity admins.Identity) (secret string, access admins.Access, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.on {
		return "", "", errNotFound
	}
	now := time.Now()
	// Nobody says when an account changes, so this is where sessions that are over
	// and not used any more go away, before they are counted.
	count := 0
	var oldestKey sessionKey
	var oldest *session
	for key, one := range s.open {
		if _, valid := s.access(one, now); !valid {
			delete(s.open, key)
			continue
		}
		if one.identity.Name() != identity.Name() {
			continue
		}
		count++
		if oldest == nil || one.began.Before(oldest.began) {
			oldestKey, oldest = key, one
		}
	}
	one := &session{identity: identity, began: now, used: now}
	access, valid := s.access(one, now)
	if !valid {
		return "", "", errLoginFailed
	}
	if count >= maxSessions {
		delete(s.open, oldestKey)
	}
	random := make([]byte, secretSize)
	_, _ = rand.Read(random) // crypto/rand.Read does not fail.
	if s.open == nil {
		s.open = make(map[sessionKey]*session)
	}
	s.open[sha256.Sum256(random)] = one
	return base64.RawURLEncoding.EncodeToString(random), access, nil
}

// find returns whose session it is and what it may do now. use prolongs it.
func (s *sessions) find(key sessionKey, use bool) (name string, access admins.Access, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.on {
		return "", "", errNotFound
	}
	one, found := s.open[key]
	if !found {
		return "", "", errNoSession
	}
	now := time.Now()
	access, valid := s.access(one, now)
	if !valid {
		delete(s.open, key)
		return "", "", errNoSession
	}
	if use {
		one.used = now
	}
	return one.identity.Name(), access, nil
}

// count is how many sessions are open, of the account called name, or of all if that is
// empty.
func (s *sessions) count(name string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	now, count := time.Now(), 0
	for _, one := range s.open {
		if _, valid := s.access(one, now); valid && (name == "" || one.identity.Name() == name) {
			count++
		}
	}
	return count
}

// Sessions is how many sessions an account has open.
func (s *Service) Sessions(account string) int { return s.sessions.count(account) }

func (s *sessions) remove(key sessionKey) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.open, key)
}

// keyOf returns the key of the session that a request names, and false if it names
// none.
func keyOf(r *http.Request) (sessionKey, bool) {
	// Browsers send one cookie of this name. A second one was set by someone else,
	// such as another host of the domain.
	cookies := r.CookiesNamed(cookieName)
	if len(cookies) != 1 {
		return sessionKey{}, false
	}
	secret, err := base64.RawURLEncoding.DecodeString(cookies[0].Value)
	if err != nil || len(secret) != secretSize {
		return sessionKey{}, false
	}
	return sha256.Sum256(secret), true
}

// setCookie sets the cookie of a session, or deletes it if the secret is empty. It has
// no time of its own, so it goes with the browser, and gonn ends the session.
func setCookie(w http.ResponseWriter, secret string) {
	cookie := &http.Cookie{
		Name: cookieName, Value: secret, Path: cookiePath,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode,
	}
	if secret == "" {
		cookie.MaxAge = -1
	}
	http.SetCookie(w, cookie)
}
