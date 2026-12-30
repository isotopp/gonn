// Package control is the protocol of a site's control socket, which the
// gonn commands use to reach the running daemon: one JSON request per
// connection, answered by one JSON response.
package control

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"time"
)

const (
	// AddressFile is the file in the site directory that holds the
	// running daemon's control socket path.
	AddressFile = ".control-address"
	// Timeout bounds the connect and, for every action but the long
	// ones (LongAction), the whole exchange.
	Timeout = 5 * time.Second
	// RequestSize bounds one request. It holds a group apply batch
	// of a few hundred thousand lines; the socket admits only the daemon's
	// user, so the bound limits memory, not trust.
	RequestSize = 8 << 20
	// ByCommand is who asks through the control socket, as the journal of
	// changes names it. No admin account may have this name.
	ByCommand = "command"
	// ByGonn is who does what nobody asked for, as the journal names it. An entry of a
	// peer has ByPeer before the name of the peer. No account can have a name with a space.
	ByGonn = "gonn"
	ByPeer = "peer "
	// ByReader is the same for a reader.
	ByReader = "reader "
)

// Request is one control action and its arguments.
type Request struct {
	Action string   `json:"action"`
	Args   []string `json:"args,omitempty"`
	// User is who used sudo to run the command, as the command says. Exchange sets it for an
	// action that is entered in the journal.
	User string `json:"user,omitempty"`
}

// noUser is how a daemon from before User existed refuses a request with one. It has then
// carried out nothing.
const noUser = `json: unknown field "user"`

// Response is the daemon's answer: the action's output, or its error. An
// action with structured output (the commands behind --output json) puts
// its reply in Data, as JSON, and no Output; the others put text in
// Output. A daemon from before Data existed sends only Output.
type Response struct {
	Output string          `json:"output,omitempty"`
	Data   json.RawMessage `json:"data,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// UnreachableError reports that no running daemon answered for the site:
// its control address could not be read (Step "find") or its socket not
// connected to (Step "connect to"), or one of them belongs to the wrong user.
type UnreachableError struct {
	Step string
	Err  error
}

func (e *UnreachableError) Error() string {
	return e.Step + " the running site: " + e.Err.Error()
}

func (e *UnreachableError) Unwrap() error { return e.Err }

// Call sends req to the daemon running the site in the site directory and
// returns its output, or the error it reported.
func Call(ctx context.Context, site string, req Request) (string, error) {
	resp, err := Exchange(ctx, site, req)
	return resp.Output, err
}

// Exchange sends req to the daemon running the site in the site directory
// and returns its whole reply, or the error it reported. A daemon that
// cannot be reached gives an *UnreachableError, and so does one of a user that
// a command does not trust with a request, which can have a password.
func Exchange(ctx context.Context, site string, req Request) (Response, error) {
	if action, known := ActionOf(req.Action); known && action.Effect != Reads {
		req.User = sudoUser()
	}
	resp, err := exchange(ctx, site, req)
	if req.User != "" && err != nil && err.Error() == noUser {
		req.User = ""
		return exchange(ctx, site, req)
	}
	return resp, err
}

func exchange(ctx context.Context, site string, req Request) (Response, error) {
	address, err := readAddress(site)
	if err != nil {
		return Response{}, &UnreachableError{Step: "find", Err: err}
	}
	dialer := net.Dialer{Timeout: Timeout}
	conn, err := dialer.DialContext(ctx, "unix", address)
	if err != nil {
		return Response{}, &UnreachableError{Step: "connect to", Err: err}
	}
	defer conn.Close()
	if err := checkPeer(site, address, conn.(*net.UnixConn)); err != nil {
		return Response{}, &UnreachableError{Step: "connect to", Err: err}
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if !LongAction(req.Action) {
		_ = conn.SetDeadline(time.Now().Add(Timeout))
	}
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return Response{}, err
	}
	var resp Response
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		return Response{}, err
	}
	if resp.Error != "" {
		return Response{}, errors.New(resp.Error)
	}
	return resp, nil
}
