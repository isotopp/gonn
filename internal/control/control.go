// Package control is the protocol of a site's control socket, which the
// gonn commands use to reach the running daemon: one JSON request per
// connection, answered by one JSON response.
package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	// storage actions, the whole exchange.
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

// Response is the daemon's answer: the action's output, or its error.
type Response struct {
	Output string `json:"output,omitempty"`
	Error  string `json:"error,omitempty"`
}

// LongAction reports whether a control action may outlast the
// control deadline: storage allocation, retained-record scans, and expiry.
func LongAction(action string) bool {
	switch action {
	case "storage.sync", "storage.buffer.list", "storage.buffer.drain", "storage.buffer.remove",
		"storage.buffer.autoremove", "storage.buffer.cleanup", "operator.expire":
		return true
	default:
		return false
	}
}

// Call sends req to the daemon running the site in the site directory and
// returns its output, or the error it reported.
func Call(ctx context.Context, site string, req Request) (string, error) {
	address, err := os.ReadFile(sitefile.Path(site, AddressFile))
	if err != nil {
		return "", fmt.Errorf("find the running site: %w", err)
	}
	dialer := net.Dialer{Timeout: Timeout}
	conn, err := dialer.DialContext(ctx, "unix", strings.TrimSuffix(string(address), "\n"))
	if err != nil {
		return "", fmt.Errorf("connect to the running site: %w", err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if !LongAction(req.Action) {
		_ = conn.SetDeadline(time.Now().Add(Timeout))
	}
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return "", err
	}
	var resp Response
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		return "", err
	}
	if resp.Error != "" {
		return "", errors.New(resp.Error)
	}
	return resp.Output, nil
}
