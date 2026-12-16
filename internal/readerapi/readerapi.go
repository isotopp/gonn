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
//	func (s *service) putSubscriptions(c *call, in subscriptionList) (any, error)
//
// The handler runs only for a valid session. in is the request's JSON body;
// a call that takes none has the type none there. c has the reader's View,
// the borrowed database, the client's address and the request, so the
// context is c.Context(), and a part of the path c.PathValue("group").
//
// The result is sent as JSON with status 200, and nil as 204. A result that
// is an http.Handler writes its own reply, such as an attachment. Either is
// sent after the database was given back. An error is sent as JSON too: an
// *apiError with its own status, code and text, reader.ErrNoArticle as 404,
// and any other as 500, with its cause only in the log. Return errNotFound
// for what is hidden, unknown or gone alike.
//
// # Locks
//
// A borrowed database is no lock, but one of few places: a handler that waits
// for something else, such as a mail server, gives it back first with
// c.DB.Return(). What must not overlap waits for its turn: the marks of one
// account (turns), and attempts to post the same article (attempts). Nobody
// waits for one of these while he has the other.
package readerapi

import (
	"net/http"

	"gonn/internal/reader"
	"gonn/internal/userdb"
	"gonn/internal/weblogin"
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
	// Stopping is closed when gonn stops, which ends the posts that are
	// being filed or mailed. A nil one never is.
	Stopping <-chan struct{}
}

type service struct {
	readers *reader.Service
	users   *userdb.Set
	logins  *weblogin.Gate
	mux     *http.ServeMux
	origins http.CrossOriginProtection
	marking turns

	stopping <-chan struct{}
	posting  attempts
}

// New returns the interface, which expects requests with their whole path,
// Prefix included, over HTTPS.
func New(options Options) http.Handler {
	s := &service{readers: options.Readers, users: options.Users, logins: options.Logins, mux: http.NewServeMux(),
		stopping: options.Stopping}
	s.route("POST /session", s.logIn)
	handle(s, "GET /session", (*service).getSession)
	handle(s, "DELETE /session", (*service).logOut)
	handle(s, "GET /groups", (*service).getGroups)
	handle(s, "PUT /subscriptions", (*service).putSubscriptions)
	handle(s, "POST /marks", (*service).postMarks)
	handle(s, "GET /later", (*service).getLater)
	handle(s, "GET /settings", (*service).getSettings)
	handle(s, "PUT /settings", (*service).putSettings)
	handle(s, "POST /articles", (*service).postArticle)
	handle(s, "POST /articles/cancel", (*service).cancelArticle)
	handle(s, "GET /articles/{id}", (*service).getArticleByID)
	handle(s, "GET /groups/{group}/articles/{number}", (*service).getArticle)
	handle(s, "GET /groups/{group}/articles/{number}/parts/{part}", (*service).getPart)
	handle(s, "GET /groups/{group}/articles/{number}/source", (*service).getSource)
	handle(s, "GET /groups/{group}/menu", (*service).getMenu)
	return s
}
