package tests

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

// Copies of names from cmd/gonn that the daemon tests use. They describe
// the site layout and the control protocol the binary implements, which
// the tests look at from outside.

// metadataFilename is the daemon's metadata store in the storage
// directory.
const metadataFilename = "metadata.sqlite"

const (
	controlAddressFile = ".control-address"
	controlTimeout     = 5 * time.Second
)

type controlRequest struct {
	Action string   `json:"action"`
	Args   []string `json:"args,omitempty"`
}

type controlResponse struct {
	Output string          `json:"output,omitempty"`
	Data   json.RawMessage `json:"data,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// callControl sends one request on the running daemon's control socket, as
// the gonn client does for an action that is not a long storage action,
// and returns the reply: Output for a text action, Data for one of the
// actions behind --output json.
func callControl(ctx context.Context, site string, req controlRequest) (controlResponse, error) {
	address, err := os.ReadFile(sitefile.Path(site, controlAddressFile))
	if err != nil {
		return controlResponse{}, fmt.Errorf("find the running site: %w", err)
	}
	dialer := net.Dialer{Timeout: controlTimeout}
	conn, err := dialer.DialContext(ctx, "unix", strings.TrimSuffix(string(address), "\n"))
	if err != nil {
		return controlResponse{}, fmt.Errorf("connect to the running site: %w", err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	_ = conn.SetDeadline(time.Now().Add(controlTimeout))
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return controlResponse{}, err
	}
	var resp controlResponse
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		return controlResponse{}, err
	}
	if resp.Error != "" {
		return controlResponse{}, errors.New(resp.Error)
	}
	return resp, nil
}
