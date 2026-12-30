// Package control is the protocol of a site's control socket, which the
// gonn commands use to reach the running daemon: one JSON request per
// connection, answered by one JSON response.
package control

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"strings"
	"time"

	"gonn/internal/sitefile"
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
)

// Request is one control action and its arguments.
type Request struct {
	Action string   `json:"action"`
	Args   []string `json:"args,omitempty"`
}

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
// connected to (Step "connect to").
type UnreachableError struct {
	Step string
	Err  error
}

func (e *UnreachableError) Error() string {
	return e.Step + " the running site: " + e.Err.Error()
}

func (e *UnreachableError) Unwrap() error { return e.Err }

// LongAction reports whether a control action may outlast the
// control deadline: storage allocation (which group.junk.enable and spam.drop do
// too), retained-record scans, the check of all of metadata.sqlite and the article
// store, a list of spam hits and a try of a rule, which read articles, expiry, and
// a mail check, which mail.timeout limits.
func LongAction(action string) bool {
	switch action {
	case "storage.sync", "group.junk.enable", "spam.drop", "spam.list", "spam.rule.try", "storage.buffer.list", "storage.buffer.drain", "storage.buffer.remove",
		"storage.buffer.autoremove", "storage.buffer.cleanup", "storage.check", "operator.expire", "mail.check":
		return true
	default:
		return false
	}
}

// Call sends req to the daemon running the site in the site directory and
// returns its output, or the error it reported.
func Call(ctx context.Context, site string, req Request) (string, error) {
	resp, err := Exchange(ctx, site, req)
	return resp.Output, err
}

// Exchange sends req to the daemon running the site in the site directory
// and returns its whole reply, or the error it reported. A daemon that
// cannot be reached gives an *UnreachableError.
func Exchange(ctx context.Context, site string, req Request) (Response, error) {
	address, err := os.ReadFile(sitefile.Path(site, AddressFile))
	if err != nil {
		return Response{}, &UnreachableError{Step: "find", Err: err}
	}
	dialer := net.Dialer{Timeout: Timeout}
	conn, err := dialer.DialContext(ctx, "unix", strings.TrimSuffix(string(address), "\n"))
	if err != nil {
		return Response{}, &UnreachableError{Step: "connect to", Err: err}
	}
	defer conn.Close()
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
