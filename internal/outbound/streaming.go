package outbound

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/nntpwire"

	"github.com/isotopp/gonn/internal/site"
)

const (
	maxCapabilityResponseSize = 64 << 10
)

// streaming negotiates once the session is open, after the login if there
// is one. A peer without CAPABILITIES is asked with MODE STREAM.
func (c *outboundClient) streaming() (bool, error) {
	if err := c.conn.SetDeadline(time.Now().Add(outboundReplyTimeout)); err != nil {
		return false, err
	}
	if err := c.command("CAPABILITIES"); err != nil {
		return false, err
	}
	code, _, err := c.response()
	if err != nil {
		return false, err
	}
	switch code {
	case 101:
		return c.readStreamingCapability()
	case 500, 501, 502:
		if err := c.command("MODE STREAM"); err != nil {
			return false, err
		}
		code, _, err := c.response()
		if err != nil {
			return false, err
		}
		switch code {
		case 203:
			return true, nil
		case 500, 501, 502:
			return false, nil
		default:
			return false, &statusError{"unexpected downstream MODE STREAM response", code}
		}
	default:
		return false, &statusError{"unexpected downstream CAPABILITIES response", code}
	}
}

func (c *outboundClient) readStreamingCapability() (bool, error) {
	found := false
	for remaining := maxCapabilityResponseSize; remaining > 0; {
		line, err := c.reader.ReadSlice('\n')
		if err != nil {
			return false, err
		}
		remaining -= len(line)
		if remaining < 0 || !bytes.HasSuffix(line, []byte("\r\n")) {
			return false, errors.New("invalid downstream capability list")
		}
		if bytes.Equal(line, []byte(".\r\n")) {
			return found, nil
		}
		keyword, _ := nntpwire.SplitToken(string(line[:len(line)-2]))
		if strings.EqualFold(keyword, "STREAMING") {
			found = true
		}
	}
	return false, errors.New("downstream capability list too large")
}

// streamReply is one downstream reply in a streaming session, or the error
// that ended the session.
type streamReply struct {
	code int
	id   string
	err  error
	at   time.Time // When the reply was read, for its round trip.
}

// startStreamReader reads replies for the rest of the connection's life. It
// stops at the first read error, which closing the connection causes. Reads
// have no deadline: the sender times out waiting for replies instead, so an
// idle connection survives between batches.
func (c *outboundClient) startStreamReader() error {
	if err := c.conn.SetReadDeadline(time.Time{}); err != nil {
		return err
	}
	c.replies = make(chan streamReply, site.DefaultOutboundWindow)
	c.readerDone = make(chan struct{})
	go func() {
		defer close(c.readerDone)
		for {
			code, text, err := c.response()
			reply := streamReply{code: code, err: err, at: time.Now()}
			if err == nil {
				reply.id, _ = nntpwire.SplitToken(strings.TrimLeft(text, " \t"))
			}
			select {
			case c.replies <- reply:
			case <-c.closed:
				return
			}
			if err != nil {
				return
			}
		}
	}()
	return nil
}

// errNoReply is the end of a session whose downstream left offers without an answer.
var errNoReply = errors.New("downstream streaming replies timed out")

// nextReply waits for the next streaming reply.
func (c *outboundClient) nextReply(ctx context.Context, timeout <-chan time.Time) (streamReply, error) {
	select {
	case reply := <-c.replies:
		return reply, reply.err
	case <-timeout:
		return streamReply{}, errNoReply
	case <-ctx.Done():
		return streamReply{}, ctx.Err()
	}
}

// pendingReply returns a reply that has already arrived, without waiting.
func (c *outboundClient) pendingReply() (streamReply, bool) {
	select {
	case reply := <-c.replies:
		return reply, true
	default:
		return streamReply{}, false
	}
}

// writeTakeThis buffers one transfer; the sender flushes when it waits.
func (c *outboundClient) writeTakeThis(id string, article []byte) error {
	if _, err := c.writer.WriteString("TAKETHIS " + id + "\r\n"); err != nil {
		return err
	}
	return c.article(article)
}
