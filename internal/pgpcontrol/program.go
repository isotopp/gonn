package pgpcontrol

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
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
	limit := p.TimeLimit
	if limit <= 0 {
		limit = DefaultTimeLimit
	}
	ctx, cancel := context.WithTimeoutCause(ctx, limit, fmt.Errorf("the program took longer than %s", limit))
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
		return answer{}, fmt.Errorf("the program failed: %w", err)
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
