package reader

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/moderators"
	"github.com/isotopp/gonn/internal/password"
	"github.com/isotopp/gonn/internal/postlimit"
	"github.com/isotopp/gonn/internal/submission"
)

// Settings are the daemon's values that logins, access and posts are
// checked against.
type Settings struct {
	Accounts Accounts
	// Catalogue is the carried catalogue. A reader sees the groups in it,
	// and the control groups, that the reader's policy allows.
	Catalogue groups.Catalogue
	// Junk is the article setting of that name. If it has effect, a reader whose
	// policy names groups.Junk sees that too. groups.Spam needs no setting.
	Junk bool
	// PathIdentity names the site in Xref and in the Path of a post.
	PathIdentity string
	// ComplaintsTo is the address a post's Injection-Info names.
	ComplaintsTo string
	// PostLimits are the post limits of an account without its own.
	PostLimits postlimit.Limits
	// Motd is the message of the day.
	Motd Motd
	// Moderators is the moderators list, which has the addresses posts to
	// moderated groups are mailed to.
	Moderators moderators.List
	// Mail says how posts to moderated groups are mailed to their
	// moderators. The zero value means that mail is off.
	Mail submission.Settings
}

// Publish replaces the settings. The daemon publishes after every change to
// any of them, so a View and a post read all of them from one step.
func (s *Service) Publish(settings Settings) {
	s.mu.Lock()
	s.settings = settings
	s.mu.Unlock()
}

// HoldPosts waits until no reader post is being filed, and keeps new posts
// from filing until release is called. A post on its way to a moderator does
// not hold it up. The daemon holds it while it changes what a post is
// authorized under, so a post is filed under one policy.
//
// On a full disk a post may not be filed until there is space. So while it
// waits, HoldPosts asks stuck now and then, and gives up with its error.
// Otherwise all later posts would wait too, instead of getting a reply.
func (s *Service) HoldPosts(ctx context.Context, stuck func() error) (release func(), err error) {
	return s.posts.Shut(ctx, stuck)
}

func (s *Service) current() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings
}

// Identity is an account with the password it was used with. It stops being
// valid for good when the account is removed or disabled, or its password
// changes, also if the account is enabled again or one with the same name or
// password follows; View and Post check that each time. The zero Identity is
// never valid.
type Identity struct {
	username  string
	verifier  string
	accountID string
	loginMark string
}

// Username is the account's name, or empty for the zero Identity.
func (i Identity) Username() string { return i.username }

// AccountID is the account's ID, which is never used again for another
// account.
func (i Identity) AccountID() string { return i.accountID }

// PasswordMark is a mark of the password the identity was made with. It
// changes with every change of the password and each time the account is
// disabled, and tells nothing about the password, so it may be kept with
// AccountID to Resume the identity later.
func (i Identity) PasswordMark() string {
	sum := sha256.Sum256([]byte(i.verifier + i.loginMark))
	return hex.EncodeToString(sum[:])
}

// Login checks a username and password. Every call costs one password hash,
// in time and memory, whether or not the account exists, so the caller must
// bound the calls that run at once, and count the failures.
func (s *Service) Login(username, secret string) (Identity, bool) {
	account, exists := s.current().Accounts[username]
	enabled := exists && !account.Disabled
	if !password.CheckLogin(account.Verifier, enabled, secret) {
		return Identity{}, false
	}
	identity := account.identity()
	if _, allowed := s.current().account(identity); !allowed {
		return Identity{}, false
	}
	return identity, true
}

// Resume returns the identity with the account ID and password mark that an
// earlier one gave, if it is still valid. It hashes no password.
func (s *Service) Resume(accountID, passwordMark string) (Identity, bool) {
	settings := s.current()
	for _, account := range settings.Accounts {
		if account.AccountID != accountID {
			continue
		}
		identity := account.identity()
		_, allowed := settings.account(identity)
		if !allowed || identity.PasswordMark() != passwordMark {
			return Identity{}, false
		}
		return identity, true
	}
	return Identity{}, false
}

// PasswordMark is that of the identities of the account.
func (a Account) PasswordMark() string { return a.identity().PasswordMark() }

func (a Account) identity() Identity {
	return Identity{username: a.Username, verifier: a.Verifier, accountID: a.AccountID, loginMark: a.LoginMark}
}

// account returns the account of identity, if it is still valid.
func (s Settings) account(identity Identity) (Account, bool) {
	account, exists := s.Accounts[identity.username]
	if !exists || account.Disabled || account.identity() != identity {
		return Account{}, false
	}
	return account, true
}
