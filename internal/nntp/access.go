package nntp

import (
	"context"
	"sync"
	"time"

	"gonn/internal/gate"
	"gonn/internal/groups"
	"gonn/internal/moderators"
	"gonn/internal/password"
	"gonn/internal/peers"
	"gonn/internal/postlimit"
	"gonn/internal/site"
	"gonn/internal/submission"
)

// Settings are the daemon's values that sessions check logins, reader
// access and reader posts against.
type Settings struct {
	// Registry is the peer registry; transit logins authenticate against it.
	Registry peers.Registry
	// Readers are the reader accounts; reader logins are allowed only when
	// ReaderEnabled is set.
	Readers       ReaderAccounts
	ReaderEnabled bool
	// Catalogue is the carried catalogue. A reader sees the groups in it
	// that the reader's policy allows.
	Catalogue groups.Catalogue
	// PathIdentity names the site in Xref and in the Path of a reader post.
	PathIdentity string
	// ComplaintsTo is the address a reader post's Injection-Info names.
	ComplaintsTo string
	// LoginDeadline is how long a session may take from its accept to a
	// successful login. Zero selects site.DefaultLoginDeadline.
	LoginDeadline time.Duration
	// PostLimits are the post limits of an account without its own.
	PostLimits postlimit.Limits
	// Motd is the message of the day LIST MOTD gives.
	Motd Motd
	// Moderators is the moderators list, which LIST MODERATORS gives and
	// which has the addresses posts to moderated groups are mailed to.
	Moderators moderators.List
	// Mail says how posts to moderated groups are mailed to their
	// moderators. The zero value means that mail is off.
	Mail submission.Settings
}

// Access holds the published Settings and the post lock, shared by the
// transit and the reader service. Use NewAccess to create one.
type Access struct {
	// A reader post is inside posts while it is checked and filed, but not
	// while it is mailed to a moderator. HoldPosts shuts it.
	posts    gate.Gate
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

// HoldPosts waits until no reader post is being filed, and keeps new posts
// from filing until release is called. A post on its way to a moderator does
// not hold it up. The daemon holds it while it changes what a post is
// authorized under, so a post is filed under one policy.
//
// On a full disk a post may not be filed until there is space. So while it
// waits, HoldPosts asks stuck now and then, and gives up with its error.
// Otherwise all later posts would wait too, instead of getting a reply.
func (a *Access) HoldPosts(ctx context.Context, stuck func() error) (release func(), err error) {
	return a.posts.Shut(ctx, stuck)
}

func (a *Access) current() Settings {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settings
}

// loginDeadline is the login deadline for a session accepted now.
func (a *Access) loginDeadline() time.Duration {
	if deadline := a.current().LoginDeadline; deadline > 0 {
		return deadline
	}
	return site.DefaultLoginDeadline
}

func (a *Access) authenticateInbound(username, secret string) (peers.FeedIdentity, bool) {
	active := a.current().Registry
	return active.AuthenticateInbound(username, secret)
}

func (a *Access) authenticateReader(username, secret string) (readerIdentity, bool) {
	a.mu.Lock()
	account, exists := a.settings.Readers[username]
	enabled := a.settings.ReaderEnabled && exists && !account.Disabled
	a.mu.Unlock()

	if !password.CheckLogin(account.Verifier, enabled, secret) {
		return readerIdentity{}, false
	}
	identity := readerIdentity{username: account.Username, verifier: account.Verifier, accountID: account.AccountID}
	if _, allowed := a.readerAccess(identity); !allowed {
		return readerIdentity{}, false
	}
	return identity, true
}

// readerAccess returns the current group policy for a live reader session.
func (a *Access) readerAccess(identity readerIdentity) (groups.Policy, bool) {
	return a.current().readerAccess(identity)
}

func (s Settings) readerAccess(identity readerIdentity) (groups.Policy, bool) {
	account, exists := s.Readers[identity.username]
	if !s.ReaderEnabled || !exists || account.Disabled || (account.Verifier != identity.verifier || account.AccountID != identity.accountID) {
		return groups.Policy{}, false
	}
	return account.policy, true
}

type readerView struct {
	policy       groups.Policy
	catalogue    groups.Catalogue
	pathIdentity string
	motd         Motd
	moderators   moderators.List
	// status is Settings.groupStatus.
	status func(groups.Group) string
}

// everyGroup is the policy of transit, which serves articles from every
// carried group.
var everyGroup, _ = groups.Compile("*")

// transitView is what transit's HEAD and STAT read through: every carried
// group.
func (a *Access) transitView() readerView {
	settings := a.current()
	return readerView{policy: everyGroup, catalogue: settings.Catalogue, pathIdentity: settings.PathIdentity}
}

func (a *Access) readerView(identity readerIdentity) (readerView, bool) {
	settings := a.current()
	policy, ok := settings.readerAccess(identity)
	return readerView{
		policy: policy, catalogue: settings.Catalogue, pathIdentity: settings.PathIdentity,
		motd: settings.Motd, moderators: settings.Moderators, status: settings.groupStatus,
	}, ok
}
