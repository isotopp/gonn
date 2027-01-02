package nntp

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"syscall"
	"testing"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/nntpwire"
)

// An error that ends the session is one of the connection, or one of gonn.
func TestReaderResult(t *testing.T) {
	t.Parallel()
	broken := &net.OpError{Op: "write", Err: os.NewSyscallError("write", syscall.EPIPE)}
	for _, c := range []struct {
		replied counters.ReaderResult
		err     error
		want    counters.ReaderResult
	}{
		{counters.ReaderOK, nil, counters.ReaderOK},
		{counters.ReaderBusy, nil, counters.ReaderBusy},
		{counters.ReaderFailed, broken, counters.ReaderFailed},
		{counters.ReaderOK, fmt.Errorf("post: %w", nntpwire.ErrArticleEnd), counters.ReaderOK}, // It had its reply.
		{counters.ReaderOK, io.EOF, counters.ReaderAborted},
		{counters.ReaderOK, broken, counters.ReaderAborted},
		{counters.ReaderOK, os.ErrDeadlineExceeded, counters.ReaderAborted}, // The client takes nothing.
		{counters.ReaderOK, net.ErrClosed, counters.ReaderAborted},
		{counters.ReaderOK, context.Canceled, counters.ReaderAborted},
		{counters.ReaderOK, tls.AlertError(80), counters.ReaderFailed},
		{counters.ReaderOK, context.DeadlineExceeded, counters.ReaderFailed},
		{counters.ReaderOK, errors.New("input/output error"), counters.ReaderFailed},
	} {
		if got := readerResult(c.replied, c.err); got != c.want {
			t.Errorf("%s with %v is %s, want %s", c.replied, c.err, got, c.want)
		}
	}
}

// Each command of a newsreader has a group on purpose. A new one belongs into one, or
// into this list.
func TestEachReaderCommandHasAGroup(t *testing.T) {
	t.Parallel()
	other := map[string]bool{"DATE": true, "MODE": true}
	for _, command := range readerCommands {
		if _, found := readerCommandGroups[command.name]; found == other[command.name] {
			t.Errorf("%s: in a group %v, among the others %v", command.name, found, other[command.name])
		}
	}
}
