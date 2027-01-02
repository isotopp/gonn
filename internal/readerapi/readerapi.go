// Package readerapi is the interface of the web newsreader: JSON over HTTPS
// below Prefix. The management listener serves it while web.readers is on.
// docs/reference/reader-api.md describes the calls.
//
// Accounts, access and articles come from the reader core (internal/reader),
// as for NNRP. What a user keeps is in the user's own database
// (internal/userdb).
//
// # Adding a call
//
// New registers each call with handle, which does everything the calls have
// in common:
//
//	handle(s, "PUT /subscriptions", (*service).putSubscriptions)
//
//	func (s *service) putSubscriptions(c *call, in subscriptionList) (subscriptionList, error)
//
// The handler runs only for a valid session. in is the request's JSON body;
// a call that takes none has the type none there. c has the reader's View,
// the borrowed database, the client's address and the request, so the
// context is c.Context(), and a part of the path c.PathValue("group").
//
// The result is sent as JSON with status 200, and one of the type nothing as
// 204. A result that is an http.Handler writes its own reply, such as an
// attachment. Either is sent after the database was given back. An error is
// sent as JSON too: an *apiError with its own text and code, which has its
// status, reader.ErrNoArticle as 404, and any other as 500, with its cause
// only in the log. Return errNotFound for what is hidden, unknown or gone
// alike.
//
// A body has at most maxBody bytes. A call that takes more is registered
// with handleUpTo, which asks for its limit at each request:
//
//	handleUpTo(s, "POST /articles", s.maxPost, (*service).postArticle)
//
// Clients rely on the calls, on the fields of their input and result, and on
// the codes of errors. TestTheCodeKeepsTheRecord compares them with
// internal/apirecord/readers-v1.txt, where an addition has to be entered. Any
// other change needs a new version (AGENTS.md).
//
// # Limits
//
// handle gives each request a place among those of its user and of the site
// (limits.go), and refuses it when there is none. A handler has workTime
// until its reply begins. No reply is written while its request has a
// database or a place for work, so a handler never writes: what it returns
// is written after it. It keeps no database open for an http.Handler.
//
// # Locks
//
// A borrowed database is no lock, but one of few places: a handler that waits
// for something else, such as a mail server, gives it back first with
// c.DB.Return(). What must not overlap waits for its turn: the marks of one
// account (turns), and attempts to post the same article (attempts). Nobody
// waits for one of these while he has the other. A search waits for a place in
// the reader core's limit, and borrows a database only once it has one. The
// counts of places have a lock too, a leaf.
package readerapi

import (
	"net/http"
	"sync/atomic"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/journal"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/userdb"
	"github.com/isotopp/gonn/internal/weblogin"
)

// Prefix is the path all calls are below.
const Prefix = "/readers/api/v1/"

// Options are what the interface is built on.
type Options struct {
	Readers *reader.Service
	// Users are the users' databases.
	Users *userdb.Set
	// Logins checks passwords and knows the client's address. The daemon
	// shares it with the peers' logins.
	Logins *weblogin.Gate
	// Journal gets the logins and logouts. Nil enters nothing.
	Journal *journal.Writer
	// Counters counts the requests. Nil counts them for nobody.
	Counters *counters.WebReader
	// Stopping is closed when gonn stops, which ends the posts that are
	// being filed or mailed. A nil one never is.
	Stopping <-chan struct{}
}

const (
	// MenuCall is the name of the call for a menu in the counters. Each
	// call is named as in New.
	MenuCall = "GET /groups/{group}/menu"
	// otherCall counts what is none of the calls.
	otherCall = "other"
)

type service struct {
	readers *reader.Service
	users   *userdb.Set
	logins  *weblogin.Gate
	journal *journal.Writer
	mux     *http.ServeMux
	calls   []registration // in the mux
	origins http.CrossOriginProtection
	marking turns
	reading menuWork
	places  places
	web     *counters.WebReader
	// unrouted counts the requests that reach no call.
	unrouted *counters.WebCall

	// unreadableLogged is when an article that a search left out was last
	// logged, in Unix nanoseconds.
	unreadableLogged atomic.Int64

	stopping <-chan struct{}
	posting  attempts
}

// New returns the interface, which expects requests with their whole path,
// Prefix included, over HTTPS.
func New(options Options) http.Handler {
	web := options.Counters
	if web == nil {
		web = new(counters.WebReader)
	}
	s := &service{
		readers: options.Readers, users: options.Users, logins: options.Logins, journal: options.Journal, mux: http.NewServeMux(),
		places: places{counters: web}, web: web, reading: newMenuWork(), stopping: options.Stopping,
	}
	noteOwnPosts(options.Readers, options.Users)
	handleLogin(s, "POST /session", maxLogin, (*service).logIn)
	handle(s, "GET /session", (*service).getSession)
	handle(s, "DELETE /session", (*service).logOut)
	handle(s, "GET /groups", (*service).getGroups)
	handle(s, "PUT /subscriptions", (*service).putSubscriptions)
	handle(s, "POST /marks", (*service).postMarks)
	handle(s, "GET /later", (*service).getLater)
	handle(s, "GET /settings", (*service).getSettings)
	handle(s, "PUT /settings", (*service).putSettings)
	handleUpTo(s, "POST /articles", s.maxPost, (*service).postArticle)
	handle(s, "POST /articles/cancel", (*service).cancelArticle)
	handle(s, "GET /articles/{id}", (*service).getArticleByID)
	handle(s, "GET /groups/{group}/articles/{number}", (*service).getArticle)
	handle(s, "GET /groups/{group}/articles/{number}/parts/{part}", (*service).getPart)
	handle(s, "GET /groups/{group}/articles/{number}/source", (*service).getSource)
	handle(s, "GET /groups/{group}/articles/{number}/thread", (*service).getThread)
	handle(s, MenuCall, (*service).getMenu)
	handle(s, "GET /search", (*service).getSearch)
	handle(s, "GET /rules", (*service).getRules)
	handle(s, "POST /rules", (*service).postRule)
	handle(s, "PUT /rules/{id}", (*service).putRule)
	handle(s, "DELETE /rules/{id}", (*service).deleteRule)
	s.unrouted = web.Call(otherCall)
	return s
}
