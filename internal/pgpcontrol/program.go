package pgpcontrol

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultTimeLimit is how long the program may run. A check takes a few
	// milliseconds.
	DefaultTimeLimit = 10 * time.Second
	// maxOutput bounds what is read of each output of the program.
	maxOutput = 64 << 10
	// noHome is a home directory that cannot exist, for commands that need
	// none: gpg finds no options, keys or locks there, and leaves no files.
	noHome = os.DevNull + "/none"
)

var (
	errNoProgram     = errors.New("no program is set")
	errTooMuchOutput = errors.New("the program wrote too much")
	errTooSlow       = errors.New("the program took longer")
	errDied          = errors.New("the program failed")
	errNoList        = errors.New("the program cannot list the keys")
)

// Program is a GnuPG 1.4. Later versions refuse the key of de.*, which is in
// the format of PGP 2, and its MD5 signatures.
type Program struct {
	// Path is the program's path, or its name to look up in PATH.
	Path string
	// TimeLimit is how long one run may take; zero means DefaultTimeLimit.
	TimeLimit time.Duration
}

// answer is what a run of the program gave.
type answer struct {
	status   string // standard output, with the lines of --status-fd
	stderr   string // messages for people, in English
	exitCode int
}

// limited returns ctx with the time limit of the program.
func (p Program) limited(ctx context.Context) (context.Context, context.CancelFunc) {
	limit := p.TimeLimit
	if limit <= 0 {
		limit = DefaultTimeLimit
	}
	return context.WithTimeoutCause(ctx, limit, fmt.Errorf("%w than %s", errTooSlow, limit))
}

// withKeyring returns the options to use the keys in a file as they are, and no
// others.
func withKeyring(path string) []string {
	return []string{"--no-default-keyring", "--keyring", path, "--secret-keyring", os.DevNull, "--trust-model", "always"}
}

// run runs the program with args and waits until it is gone. The program gets
// stdin on its standard input and extra on descriptor 3, which gpg reads as
// the file "-&3" after --enable-special-filenames. It gets no variables of
// gonn's environment. An exit code other than 0 is no error; an error means
// that the program did not run to its end or wrote too much.
//
// Nothing from an article may be in args.
func (p Program) run(ctx context.Context, home string, stdin, extra []byte, args ...string) (answer, error) {
	if p.Path == "" {
		return answer{}, errNoProgram
	}
	ctx, cancel := p.limited(ctx)
	defer cancel()

	cmd := exec.CommandContext(ctx, p.Path, append([]string{"--homedir", home, "--no-options", "--batch", "--no-tty",
		"--quiet", "--allow-weak-digest-algos", "--status-fd", "1"}, args...)...)
	cmd.Env = []string{"LC_ALL=C"}
	// Do not wait for a child of the program that keeps the output open.
	cmd.WaitDelay = time.Second
	var stdout, stderr boundedBuffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(stdin), &stdout, &stderr

	reader, writer, err := os.Pipe()
	if err != nil {
		return answer{}, err
	}
	cmd.ExtraFiles = []*os.File{reader}
	err = cmd.Start()
	_ = reader.Close()
	if err != nil {
		_ = writer.Close()
		return answer{}, err
	}
	go func() {
		// The program may end without reading all of it.
		_, _ = writer.Write(extra)
		_ = writer.Close()
	}()
	err = cmd.Wait()
	_ = writer.Close() // ends a write that nobody reads

	var exit *exec.ExitError
	switch {
	case stdout.full || stderr.full:
		return answer{}, errTooMuchOutput
	case err != nil && ctx.Err() != nil:
		return answer{}, context.Cause(ctx)
	case err != nil && (!errors.As(err, &exit) || !exit.Exited()):
		return answer{}, fmt.Errorf("%w: %w", errDied, err)
	}
	return answer{status: stdout.kept.String(), stderr: stderr.kept.String(), exitCode: cmd.ProcessState.ExitCode()}, nil
}

// boundedBuffer keeps up to maxOutput bytes and refuses more, which closes
// the pipe that the program writes to. The buffer is not embedded: io.Copy
// would find its ReadFrom, which knows no bound.
type boundedBuffer struct {
	kept bytes.Buffer
	full bool
}

func (b *boundedBuffer) Write(data []byte) (int, error) {
	if b.kept.Len()+len(data) > maxOutput {
		b.full = true
		return 0, errors.New("too much output")
	}
	return b.kept.Write(data)
}

// Version runs the program and returns the version of GnuPG that it is, such
// as 1.4.23. Without an error, signatures can be checked with it. A GnuPG of
// another series is an error: it would call each message of de.* one that
// cannot be checked.
func (p Program) Version(ctx context.Context) (string, error) {
	answer, err := p.run(ctx, noHome, nil, nil, "--version")
	if err != nil {
		return "", errors.New(printable(err.Error()))
	}
	line, _, _ := strings.Cut(answer.status, "\n")
	version, isGnuPG := strings.CutPrefix(strings.TrimSpace(line), "gpg (GnuPG) ")
	switch {
	case answer.exitCode != 0 || !isGnuPG:
		return "", errors.New(printable(p.Path + " is not GnuPG"))
	case !strings.HasPrefix(version, "1.4."):
		return "", errors.New(printable(p.Path + " is GnuPG " + version + ", and only GnuPG 1.4 can check all signatures"))
	}
	return printable(version), nil
}

// KeyState is what GnuPG says of a key or subkey.
type KeyState struct {
	// Revoked is whether its owner has withdrawn it, or the primary key of a
	// subkey. GnuPG has checked the revocation: a forged one does not count.
	Revoked bool
	// Expires is when the key ends or ended, zero if it does not.
	Expires time.Time
}

// KeyStates asks the program about the keys and subkeys in the file keyring, by
// fingerprint: all, or only the keys with the fingerprints given.
func (p Program) KeyStates(ctx context.Context, keyring string, fingerprints ...string) (map[string]KeyState, error) {
	keyring, err := filepath.Abs(keyring)
	if err != nil {
		return nil, err
	}
	answer, err := p.run(ctx, noHome, nil, nil, append(append(withKeyring(keyring), "--with-colons", "--fixed-list-mode",
		"--fast-list-mode", "--fingerprint", "--fingerprint", "--list-keys", "--"), fingerprints...)...)
	if err != nil {
		return nil, err
	}
	if answer.exitCode != 0 {
		said, _, _ := strings.Cut(strings.TrimSpace(answer.stderr), "\n")
		return nil, fmt.Errorf("%w: %s", errNoList, printable(said))
	}
	return readKeyStates(answer.status), nil
}

// readKeyStates reads a list of keys (doc/DETAILS of GnuPG): a line pub or sub
// with the state in the second field and the end in the seventh, and after it a
// line fpr with the fingerprint in the tenth. The state is r for a revoked key,
// also if it is past its date.
func readKeyStates(list string) map[string]KeyState {
	states := map[string]KeyState{}
	var state KeyState
	revoked := false // The primary key.
	for line := range strings.Lines(list) {
		fields := strings.Split(line, ":")
		if len(fields) < 10 {
			continue // A line of --status-fd, or about trust.
		}
		switch fields[0] {
		case "pub", "sub":
			if fields[0] == "pub" {
				revoked = fields[1] == "r"
			}
			state = KeyState{Revoked: revoked || fields[1] == "r"}
			if seconds, err := strconv.ParseInt(fields[6], 10, 64); err == nil {
				state.Expires = time.Unix(seconds, 0).UTC()
			}
		case "fpr":
			states[fields[9]] = state
		}
	}
	return states
}
