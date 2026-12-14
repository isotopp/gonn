//go:build conformance

package conformance

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// The test INN lives in ~/inn on server.local, reached over ssh as kris
// (inn-setup.md). The harness only reads from it.
const (
	innHome   = "/home/kris/inn"
	innTarget = "kris@server.local"
	innSSHKey = ".ssh/codex" // under the home directory
)

// grephistoryFlags are grephistory's options; each only changes what it
// prints.
var grephistoryFlags = []string{"-e", "-l", "-n", "-q", "-s", "-t", "-v"}

// A Message-ID for the remote shell: printable ASCII in angle brackets,
// without the single quote that would end its quoting.
var shellSafeMessageID = regexp.MustCompile(`^<[\x21-\x26\x28-\x3b\x3d\x3f-\x7e]+>$`)

// innCommand returns the remote command line for an allowed read-only
// command, or an error for any other. The only allowed command is
// grephistory with its options and one Message-ID.
func innCommand(args ...string) (string, error) {
	if len(args) == 0 || args[0] != "grephistory" {
		return "", fmt.Errorf("command %q refused: only grephistory may run on the test INN", args)
	}
	if len(args) < 2 || !shellSafeMessageID.MatchString(args[len(args)-1]) {
		return "", fmt.Errorf("grephistory %q refused: it takes options and one Message-ID", args[1:])
	}
	line := []string{"INNCONF=" + innHome + "/etc/inn.conf", innHome + "/bin/grephistory"}
	for _, option := range args[1 : len(args)-1] {
		if !slices.Contains(grephistoryFlags, option) {
			return "", fmt.Errorf("grephistory option %q refused", option)
		}
		line = append(line, option)
	}
	return strings.Join(append(line, "'"+args[len(args)-1]+"'"), " "), nil
}

// INN runs allowed commands on the test INN over ssh.
type INN struct {
	ssh string // the ssh binary; empty means "ssh" from PATH
}

// Run runs an allowed command on the server and returns its standard
// output. A refused command never reaches ssh.
func (inn *INN) Run(ctx context.Context, args ...string) ([]byte, error) {
	remote, err := innCommand(args...)
	if err != nil {
		return nil, err
	}
	ssh := inn.ssh
	if ssh == "" {
		ssh = "ssh"
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	key := filepath.Join(home, innSSHKey)
	cmd := exec.CommandContext(ctx, ssh, "-i", key, "-o", "BatchMode=yes", "-o", "ConnectTimeout=10", innTarget, remote)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	if err != nil {
		return stdout.Bytes(), &RemoteError{Args: args, Err: err, Stderr: strings.TrimSpace(stderr.String())}
	}
	return stdout.Bytes(), nil
}

// InHistory reports whether INN's history holds the Message-ID, from
// grephistory: a storage token and status 0 if so, "not found" and status 1
// if not.
func (inn *INN) InHistory(ctx context.Context, messageID string) (bool, error) {
	out, err := inn.Run(ctx, "grephistory", messageID)
	var remote *RemoteError
	var exit *exec.ExitError
	switch {
	case err == nil && bytes.HasPrefix(out, []byte("@")):
		return true, nil
	case errors.As(err, &remote) && errors.As(err, &exit) && exit.ExitCode() == 1 && strings.Contains(remote.Stderr, "not found"):
		return false, nil
	case err == nil:
		return false, fmt.Errorf("grephistory %s: unexpected output %q", messageID, out)
	default:
		return false, err
	}
}

// RemoteError is a failed remote command, with its standard error.
type RemoteError struct {
	Args   []string
	Err    error
	Stderr string
}

func (e *RemoteError) Error() string {
	return fmt.Sprintf("%s on %s: %v: %s", strings.Join(e.Args, " "), innTarget, e.Err, e.Stderr)
}

func (e *RemoteError) Unwrap() error { return e.Err }
