package adminapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"gonn/internal/admins"
	"gonn/internal/control"
	"gonn/internal/loginguard"
	"gonn/internal/site"
	"gonn/internal/webserver"
)

const (
	// maxAtOnce is how many requests of all accounts gonn works on at once.
	maxAtOnce = 16
	// maxReadOnly is how many places may be taken, at most, for a read-only account to
	// get the last of them. The rest is for accounts with full access. Requests at the
	// same moment can take a few more.
	maxReadOnly = maxAtOnce / 2
	// maxBody is the largest request body in bytes, but for bodyLimit, and maxLogin that of a login. A
	// password has at most 1,024 bytes, and JSON may write each as six.
	maxBody  = 1 << 20
	maxLogin = 16 << 10
	// workTime is how long a request waits for its actions. They go on after it.
	workTime = 2 * time.Minute
	// loginService names this interface in the lines of failed logins.
	loginService = "admin"
)

// registration is a call as it was registered.
type registration struct {
	pattern string
	// readOnly is set if a read-only account may use the call.
	readOnly bool
	// login is set for the one call that needs no session.
	login   bool
	input   reflect.Type
	actions []string
	// marking counts the options that say how the thing that the call changes is
	// marked. kind is that of the thing, or nil, and each is set if there are
	// several.
	marking int
	kind    *kind
	each    bool
	// maxBody is the largest request body in bytes.
	maxBody int64
}

// option changes a registration.
type option func(*registration)

// forReadOnly opens a call to read-only accounts. It is for statistics only.
func forReadOnly(r *registration) { r.readOnly = true }

// bodyLimit lets the body of a call have more than maxBody bytes.
func bodyLimit(bytes int64) option {
	return func(r *registration) { r.maxBody = bytes }
}

// none is the input of a call that takes none.
type none struct{}

// nothing is the result of a call that answers with no body, and status 204.
type nothing struct{}

// textAnswer is the reply of an action that has only text.
type textAnswer struct {
	Text string `json:"text"`
}

// work is what a call does with its input, and the actions it may run for that.
type work[In any] struct {
	actions []string
	run     func(*call, In) (any, error)
}

// act runs one action, to which arguments gives the arguments, and answers with its
// reply.
func act[In any](action string, arguments func(*call, In) []string) work[In] {
	return do(func(c *call, in In) (any, error) { return c.run(action, arguments(c, in)...) }, action)
}

// do runs a function, which may run these actions with call.run. Its error is sent as
// writeError says.
func do[In any](run func(*call, In) (any, error), actions ...string) work[In] {
	return work[In]{actions, run}
}

// call is a request with a valid session, whose account may use the call.
type call struct {
	*http.Request
	// Name is that of the account, and Access what it may do.
	Name   string
	Access admins.Access

	service *Service
	session sessionKey
	entry   registration
	// places are what the request holds: its place, and its turn if it can change
	// something.
	places []*place
	// checked is set while an action may change something.
	checked bool
}

// run runs a control action for the account, and returns its reply as JSON. It
// returns when the action is done, or with an error when the request ends first,
// while the action goes on. It begins none after that.
func (c *call) run(action string, args ...string) (json.RawMessage, error) {
	if !slices.Contains(c.entry.actions, action) {
		return nil, fmt.Errorf("the call is not registered with the action %s", action)
	}
	if err := c.ended(); err != nil {
		return nil, err
	}
	if err := c.mayRun(action); err != nil {
		return nil, err
	}
	type reply struct {
		data json.RawMessage
		err  error
	}
	done := make(chan reply, 1)
	for _, place := range c.places {
		place.share()
	}
	c.service.actions.Go(func() {
		for _, place := range c.places {
			defer place.leave()
		}
		data, err := c.service.act(c.service.options.Context, c.Name, control.Request{Action: action, Args: args})
		done <- reply{data, err}
	})
	select {
	case got := <-done:
		return got.data, got.err
	case <-c.Context().Done():
		return nil, c.ended()
	}
}

// mayRun returns an error if an action would change something that was not checked.
func (c *call) mayRun(action string) error {
	if !changesSite(action) {
		return nil
	}
	if !c.checked {
		return fmt.Errorf("the call runs %s without a check of the mark", action)
	}
	c.checked = !c.entry.each
	return nil
}

// ended returns an error if the request has ended before its work.
func (c *call) ended() error {
	if err := c.Context().Err(); !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return errStillRunning
}

// act runs a control action, and returns its reply as JSON. An error is a
// *control.Refusal, or errUnavailable if the action was cut short, or a fault for the
// log.
func (s *Service) act(ctx context.Context, account string, req control.Request) (json.RawMessage, error) {
	resp, err := s.options.Act(ctx, account, req)
	switch err := err.(type) {
	case nil:
	case *control.Refusal:
		return nil, err
	default:
		if errors.Is(err, context.Canceled) {
			return nil, errUnavailable
		}
		// The log must not have a password that the error quotes.
		return nil, errors.New(control.Describe(req, err.Error(), site.IsSetting).Error)
	}
	if resp.Data != nil {
		return resp.Data, nil
	}
	return json.Marshal(textAnswer{resp.Output})
}

// place is one of the maxAtOnce, or the turn of the changes. The request has it, and
// each action that it began. It is free when all have left.
type place struct {
	all     chan struct{}
	holders atomic.Int32
}

// enter takes a place, or returns false if there is none for this access. Nobody waits
// for one.
func (s *Service) enter(access admins.Access) (*place, bool) {
	if access != admins.Full && len(s.places) >= maxReadOnly {
		return nil, false
	}
	select {
	case s.places <- struct{}{}:
		return newPlace(s.places), true
	default:
		return nil, false
	}
}

func newPlace(all chan struct{}) *place {
	p := &place{all: all}
	p.share()
	return p
}

func (p *place) share() { p.holders.Add(1) }

func (p *place) leave() {
	if p.holders.Add(-1) == 0 {
		<-p.all
	}
}

// handle registers a call. pattern is a method and a path below Prefix, in the syntax
// of http.ServeMux.
func handle[In any](s *Service, pattern string, w work[In], options ...option) {
	entry := registration{pattern: pattern, input: reflect.TypeFor[In](), actions: w.actions, maxBody: maxBody}
	for _, set := range options {
		set(&entry)
	}
	entry.checkMarking()
	if entry.kind != nil {
		entry.actions = slices.Concat(entry.actions, entry.kind.actions)
	}
	s.route(entry, func(rw http.ResponseWriter, r *http.Request) (any, error) {
		key, named := keyOf(r)
		if !named {
			return nil, s.noSession(entry)
		}
		// The page also asks when nobody uses it, and says so.
		use := r.Method != http.MethodGet || r.Header.Get(RefreshHeader) == ""
		_, access, err := s.sessions.find(key, use)
		if err == errNoSession {
			return nil, s.noSession(entry)
		} else if err != nil {
			return nil, err
		}
		if err := entry.allows(access); err != nil {
			return nil, err
		}
		if err := checkContentType(r); err != nil {
			return nil, err
		}
		// Only now, so that nobody without a session takes a place.
		ours, ok := s.enter(access)
		if !ok {
			return nil, errBusy
		}
		defer ours.leave()
		var in In
		if err := readInput(rw, r, entry.maxBody, &in); err != nil {
			return nil, err
		}
		// A writer without deadlines needs no time. The answer that an action goes
		// on needs some after workTime.
		_ = webserver.AllowWork(rw, turnWait+workTime+webserver.Timeout)
		places := []*place{ours}
		if entry.marking > 0 {
			turn, err := s.takeTurn(r.Context())
			if err != nil {
				return nil, err
			}
			defer turn.leave()
			places = append(places, turn)
		}
		// The body and the turn may have taken a while.
		name, access, err := s.sessions.find(key, false)
		if err != nil {
			return nil, err
		}
		if err := entry.allows(access); err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(r.Context(), workTime)
		defer cancel()
		c := &call{
			Request: r.WithContext(ctx), Name: name, Access: access,
			service: s, session: key, entry: entry, places: places, checked: entry.kind == nil,
		}
		if entry.kind != nil && !entry.each {
			if err := c.check(r.PathValue(entry.kind.name), r.Header.Get(MarkHeader)); err != nil {
				return nil, err
			}
		}
		return w.run(c, in)
	})
}

// hasWildcard reports whether the path of a pattern has the wildcard {name}.
func hasWildcard(pattern, name string) bool { return strings.Contains(pattern, "{"+name+"}") }

// allows returns errReadOnly if the access is too little for the call.
func (r registration) allows(access admins.Access) error {
	if access == admins.Full || access == admins.ReadOnly && r.readOnly {
		return nil
	}
	return errReadOnly
}

// noSession is the error for a request without a session. Only the calls for the
// session tell that there is no account, and all others nothing about the site.
func (s *Service) noSession(entry registration) error {
	if strings.HasSuffix(entry.pattern, " /session") && len(s.options.Accounts.Accounts()) == 0 {
		return errNoAccounts
	}
	return errNoSession
}

type credentials struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

// handleLogin registers the call that needs no session: it checks a password and
// begins a session with a new secret. A session that the request came with does not
// matter.
func handleLogin(s *Service, pattern string) {
	entry := registration{pattern: pattern, login: true, readOnly: true, input: reflect.TypeFor[credentials](), maxBody: maxLogin}
	s.route(entry, func(w http.ResponseWriter, r *http.Request) (any, error) {
		if err := checkContentType(r); err != nil {
			return nil, err
		}
		var in credentials
		if err := readJSON(w, r, entry.maxBody, &in); err != nil {
			return nil, err
		}
		var identity admins.Identity
		if refusal := s.options.Logins.CheckAdmin(w, r, loginService, in.Name, func() (ok bool) {
			identity, ok = s.options.Accounts.Login(in.Name, in.Password)
			return ok
		}); refusal != nil {
			switch refusal.Status {
			case http.StatusUnauthorized:
				if s.noSession(entry) == errNoAccounts {
					return nil, errNoAccounts
				}
				return nil, errLoginFailed
			case http.StatusTooManyRequests:
				return nil, &apiError{status: http.StatusTooManyRequests, code: "locked_out",
					text: "Too many failed logins from your address. Try again later.", retryAfter: refusal.RetryAfterSeconds()}
			}
			return nil, errUnavailable
		}
		secret, access, err := s.sessions.begin(identity)
		if err != nil {
			return nil, err
		}
		loginguard.LogSuccess(loginService, identity.Name(), string(access), s.options.Logins.ClientAddress(r))
		setCookie(w, secret)
		return sessionInfo{identity.Name(), access}, nil
	})
}

// route registers a handler, and writes its result or error.
func (s *Service) route(entry registration, run func(http.ResponseWriter, *http.Request) (any, error)) {
	method, path, _ := strings.Cut(entry.pattern, " ")
	for _, name := range entry.actions {
		action, found := control.ActionOf(name)
		if !found {
			panic(entry.pattern + ": there is no action " + name)
		}
		if action.Effect != control.Reads && (method == http.MethodGet || entry.readOnly) {
			panic(entry.pattern + " runs " + name + ", which is entered in the journal")
		}
	}
	s.calls = append(s.calls, entry)
	s.mux.HandleFunc(method+" "+strings.TrimSuffix(Prefix, "/")+path, func(w http.ResponseWriter, r *http.Request) {
		result, err := run(w, r)
		if err != nil {
			writeError(w, r, err)
			return
		}
		switch result := result.(type) {
		case nothing:
			w.WriteHeader(http.StatusNoContent)
			return
		case http.Handler:
			result.ServeHTTP(w, r)
			return
		}
		body, err := json.Marshal(result)
		if err != nil {
			writeError(w, r, err)
			return
		}
		sendJSON(w, http.StatusOK, body)
	})
}

func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	header := w.Header()
	header.Set("Cache-Control", "no-store")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	header.Set("Cross-Origin-Resource-Policy", "same-origin")
	if !s.sessions.offered() {
		writeError(w, r, errNotFound)
		return
	}
	if !fromHere(r) {
		writeError(w, r, errOtherSite)
		return
	}
	// Before the call is looked up: an old page may ask for one that is gone.
	if !slices.Contains(s.options.Builds, r.Header.Get(BuildHeader)) {
		writeError(w, r, errReload)
		return
	}
	if handler, pattern := s.mux.Handler(r); pattern == "" {
		// The mux answers in plain text. Keep only what it found.
		probe := probe{header: make(http.Header)}
		handler.ServeHTTP(&probe, r)
		if probe.status == http.StatusMethodNotAllowed {
			header.Set("Allow", probe.header.Get("Allow"))
			writeError(w, r, errWrongMethod)
			return
		}
		writeError(w, r, errNotFound)
		return
	}
	s.mux.ServeHTTP(w, r)
}

// probe takes a reply and keeps its status and headers.
type probe struct {
	header http.Header
	status int
}

func (p *probe) Header() http.Header            { return p.header }
func (p *probe) Write(data []byte) (int, error) { return len(data), nil }
func (p *probe) WriteHeader(status int)         { p.status = status }

// fromHere reports whether a request comes from a page of this origin, or from no page
// at all, such as from a program. Unlike http.CrossOriginProtection, it holds for a GET
// too, and another port of this host is another origin.
func fromHere(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return true
	case "": // An old browser, or none.
	default:
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	from, err := url.Parse(origin)
	return err == nil && from.Scheme == "https" && from.Host == r.Host
}

// checkContentType refuses a changing request that is not declared as JSON.
func checkContentType(r *http.Request) error {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodDelete:
		return nil
	}
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		return errNotJSON
	}
	return nil
}

// readInput reads the input of a call: the query of a GET, or the body of any other.
// Neither may have what the other is for.
func readInput(w http.ResponseWriter, r *http.Request, limit int64, in any) error {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return badRequest("The query of the address is not valid.")
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return readQuery(query, in)
	}
	if err := readQuery(query, new(none)); err != nil {
		return err
	}
	if _, empty := in.(*none); empty && (r.Method == http.MethodDelete || r.ContentLength == 0) {
		return nil
	}
	return readJSON(w, r, limit, in)
}

// readQuery puts the query into the fields of in, a pointer to a struct, by their json
// tags. A field is a string, an int, a pointer to one of them for one that may be
// missing, or a list of strings for one that may come more than once.
func readQuery(query url.Values, in any) error {
	value := reflect.ValueOf(in).Elem()
	fields := map[string]reflect.Value{}
	for i := range value.NumField() {
		if name, _, _ := strings.Cut(value.Type().Field(i).Tag.Get("json"), ","); name != "" {
			fields[name] = value.Field(i)
		}
	}
	for name, given := range query {
		field, known := fields[name]
		if !known {
			return badRequest("The query has the unknown field " + strconv.Quote(name) + ".")
		}
		if field.Type() == reflect.TypeFor[[]string]() {
			field.Set(reflect.ValueOf(given))
			continue
		}
		if len(given) > 1 {
			return badRequest("The query has the field " + strconv.Quote(name) + " more than once.")
		}
		if field.Kind() == reflect.Pointer {
			field.Set(reflect.New(field.Type().Elem()))
			field = field.Elem()
		}
		switch field.Kind() {
		case reflect.String:
			field.SetString(given[0])
		case reflect.Int:
			number, err := strconv.Atoi(given[0])
			if err != nil {
				return badRequest("The field " + strconv.Quote(name) + " must be a number.")
			}
			field.SetInt(int64(number))
		default:
			return fmt.Errorf("a query cannot fill the field %s of the type %s", name, field.Type())
		}
	}
	return nil
}

// readJSON reads a body of at most limit bytes into value. It refuses fields that
// value does not have. No error has a value of the body, which can be a password.
func readJSON(w http.ResponseWriter, r *http.Request, limit int64, value any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(value)
	if err == nil {
		if _, err = decoder.Token(); err == io.EOF {
			return nil
		} else if err == nil {
			return badRequest("The body has more than one JSON value.")
		}
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return errTooLarge
	}
	if wrong, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
		return badRequest("The field " + strconv.Quote(wrong.Field) + " has the wrong type.")
	}
	if unknown, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
		return badRequest("The body has the unknown field " + unknown + ".")
	}
	return badRequest("The body is not valid JSON.")
}

func sendJSON(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(body, '\n'))
}
