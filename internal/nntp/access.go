package nntp

import (
	"sync"
	"time"

	"github.com/isotopp/gonn/internal/peers"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/site"
)

// Settings are the daemon's values that the sessions themselves work from.
// What a reader may do is decided by the reader core, from its own settings.
type Settings struct {
	// Registry is the peer registry; transit logins authenticate against it.
	Registry peers.Registry
	// PathIdentity is the site's own Path identity, which an offered article
	// must not name.
	PathIdentity string
	// LoginDeadline is how long a session may take from its accept to a
	// successful login. For one of a legacy peer that feeds, it begins with
	// STARTTLS or MODE READER. Zero selects site.DefaultLoginDeadline.
	LoginDeadline time.Duration
	// SessionsPerReader is how many sessions one reader account may have. A
	// change holds for logins after it. Zero selects
	// site.DefaultSessionsPerReader.
	SessionsPerReader int
}

// Access holds the published Settings. Use NewAccess to create one.
type Access struct {
	mu       sync.Mutex
	settings Settings
}

// NewAccess returns the access state for the first settings.
func NewAccess(settings Settings) *Access {
	return &Access{settings: settings}
}

// Publish replaces the settings. The daemon publishes after every change to
// any of them, so the sessions read all of them from one step.
func (a *Access) Publish(settings Settings) {
	a.mu.Lock()
	a.settings = settings
	a.mu.Unlock()
}

func (a *Access) current() Settings {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settings
}

// loginDeadline is the login deadline for a session that is accepted now, or
// that stops being one of a legacy peer (leaveLegacy).
func (a *Access) loginDeadline() time.Duration {
	if deadline := a.current().LoginDeadline; deadline > 0 {
		return deadline
	}
	return site.DefaultLoginDeadline
}

func (a *Access) sessionsPerReader() int {
	if limit := a.current().SessionsPerReader; limit > 0 {
		return limit
	}
	return site.DefaultSessionsPerReader
}

func (a *Access) authenticateInbound(username, secret string) (peers.FeedIdentity, bool) {
	active := a.current().Registry
	return active.AuthenticateInbound(username, secret)
}

// loginReader checks a reader's login. It hashes the password also while
// reader mode is off, so the time it takes does not tell.
func (s *Service) loginReader(username, secret string) (reader.Identity, bool) {
	identity, ok := s.readers.Login(username, secret)
	if !ok || !s.readerEnabled() {
		return reader.Identity{}, false
	}
	return identity, true
}

// readerView returns what the session's reader may see now, or false if the
// login is no longer valid.
func (s *nntpSession) readerView() (*reader.View, bool) {
	if !s.service.readerEnabled() {
		return nil, false
	}
	return s.service.readers.View(s.readerIdentity)
}
