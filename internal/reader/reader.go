// Package reader is the reader core: the accounts of local readers and what
// they may do. It checks logins, says which groups an account sees, finds
// articles in them, and posts, with the post limits and the mail to
// moderators. It knows nothing of NNTP, HTTP, sessions or reply codes. Each
// interface for readers is built on it, so every access rule exists once.
//
// # Use
//
// Login turns a username and password into an Identity; Resume does so for
// one that was kept. View returns what an Identity may see at this moment,
// and everything read goes through it. Post posts for an Identity. View and
// Post check each time that the Identity is still valid.
//
// Whether an interface for readers is switched on is that interface's own
// matter, as are the slots and the delays of its logins.
//
// The package also reads and changes the accounts file, and reads the
// message of the day.
//
// # Settings
//
// The daemon owns the Settings and hands them over with Publish after every
// change, in one step. The Service keeps the last copy and reads it under
// its own lock, so it never takes the daemon's mutex. Articles are filed
// through admission, which keeps its own article settings and catalogue.
//
// # Locks
//
// The post lock is a gate (package gate). Posts are inside while they are
// checked and filed, and HoldPosts shuts it, which the daemon calls before a
// change to what a post is authorized under. HoldPosts gives up if a post
// cannot be filed because the disk is full. So a post sees the reader's policy, the
// catalogue and the settings of one moment. The settings lock guards the
// published Settings and the function of NotePosts, and nothing else is taken
// while it is held. The counter of the post limits (postlimit.Counter) has a
// lock of its own, held only within a call, so a slot can be given back
// without the post lock.
//
// A post for a moderator is mailed without any lock. While the post lock is
// held, the post is checked, and the address, the mail settings and the
// slots of the post limits are taken (moderatorMail); then the lock is
// released and the mail is sent. A mail server that hangs so holds up only
// the poster, not reload or another post.
//
// Lock order: the post lock, the daemon's mutex (when a caller holds it, as
// for Publish), admission's and storage's locks, then the settings lock.
// Nothing in this package takes the daemon's mutex, and admission and storage
// are called with no lock of this package held other than the post lock. The
// wait for the sync round holds none.
package reader

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/gate"
	"github.com/isotopp/gonn/internal/headerfile"
	"github.com/isotopp/gonn/internal/postlimit"
	"github.com/isotopp/gonn/internal/searchlimit"
	"github.com/isotopp/gonn/internal/storage"
	"github.com/isotopp/gonn/internal/submission"
)

// ArticleStore is what reading needs from the article store. Posts go
// through admission.
type ArticleStore interface {
	GroupArticles(ctx context.Context, group string, first, last int64, limit int) ([]articles.GroupArticle, error)
	PreviousGroupArticle(ctx context.Context, group string, before int64) (articles.GroupArticle, bool, error)
	GroupWatermarks(ctx context.Context, group string) (articles.GroupWatermarks, error)
	GroupSummary(ctx context.Context, group string) (articles.GroupSummary, error)
	IndexedArticle(ctx context.Context, messageID string) (articles.IndexedArticle, error)
}

// HeaderFile is the header file of the site, with which a View searches. The
// daemon's is a headerfollow.Follower.
type HeaderFile interface {
	// Complete reports whether there is a file with all articles but the latest.
	Complete() bool
	Search(ctx context.Context, query headerfile.Query) ([]headerfile.Hit, error)
	Thread(ctx context.Context, messageIDs []string, limit int) ([]headerfile.Hit, error)
}

// Service is the reader core. The daemon has one, which its interfaces for
// readers share, so the post limits hold over all of them. Use New to
// create one. It is safe for concurrent use.
type Service struct {
	admission *admission.Service
	articles  ArticleStore
	storage   *storage.Manager
	syncNow   func(context.Context) error
	headers   HeaderFile // or nil
	searches  *searchlimit.Limit

	// A post is inside posts while it is checked and filed, but not while it
	// is mailed to a moderator. HoldPosts shuts it.
	posts    gate.Gate
	mu       sync.Mutex
	settings Settings
	notePost func(ctx context.Context, accountID, messageID string)

	counter   *postlimit.Counter    // Posts of each account in the last hour.
	submitter *submission.Submitter // Mails posts to moderators.
	// unsendableLogged is when a post that cannot be mailed at all was last
	// logged, in Unix nanoseconds.
	unsendableLogged atomic.Int64
}

// Options are what a Service needs from the daemon.
type Options struct {
	Admission *admission.Service
	Articles  ArticleStore
	Storage   *storage.Manager
	// SyncNow, when set, waits for a sync round that starts after the
	// call. A post is confirmed only once it returns nil, so the post is on
	// disk when the poster learns of it. It returns only the errors that
	// leave the post itself not durable: the daemon's leaves out those of
	// peer queues.
	SyncNow func(context.Context) error

	// Headers is the header file. Without one, no View can search.
	Headers HeaderFile

	// PostCounter counts the posts of each account for its limits. Nil
	// selects a counter of the service's own.
	PostCounter *postlimit.Counter

	// Submitter mails posts to moderators. The daemon shares one, so its
	// limit holds for all mail. Nil selects one of the service's own.
	Submitter *submission.Submitter
}

// New returns a reader core with its first settings.
func New(options Options, settings Settings) *Service {
	counter := options.PostCounter
	if counter == nil {
		counter = postlimit.New(nil)
	}
	submitter := options.Submitter
	if submitter == nil {
		submitter = submission.New()
	}
	return &Service{
		admission: options.Admission,
		articles:  options.Articles,
		storage:   options.Storage,
		syncNow:   options.SyncNow,
		headers:   options.Headers,
		searches:  searchlimit.New(),
		settings:  settings,
		counter:   counter,
		submitter: submitter,
	}
}

// Searches is the limit of the searches at a time. It holds over all interfaces
// for readers, each of which has places of its own. They begin each search with
// it, and it takes no other lock.
func (s *Service) Searches() *searchlimit.Limit { return s.searches }
