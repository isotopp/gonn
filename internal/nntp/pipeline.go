package nntp

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	"gonn/internal/counters"
	"gonn/internal/nntpwire"
)

const (
	// Streaming commands a session reads ahead of their replies. Bounding
	// the depth bounds the article bytes one session holds in memory.
	nntpPipelineDepth = 64
	// Transit sessions read whole articles, so a larger buffer saves reads.
	transitBufferSize = 64 << 10
)

// nntpReply is one response line. A closing reply ends the session after it
// is written, as a streaming deferral must.
// A reply with a start time is timed as its command's reply.
type nntpReply struct {
	code    int
	text    string
	close   bool
	command counters.Command
	since   time.Time
}

func newReply(code int, text string) nntpReply { return nntpReply{code: code, text: text} }

func (r nntpReply) closing() nntpReply {
	r.close = true
	return r
}

func (r nntpReply) write(to io.Writer) error {
	_, err := fmt.Fprintf(to, "%03d %s\r\n", r.code, r.text)
	return err
}

// replyPipeline lets a streaming session read and file further articles while
// earlier ones are still being filed. Replies leave in command order from one
// writer goroutine, which flushes only when it has to wait, so a burst of
// replies shares one TLS record.
type replyPipeline struct {
	replies chan chan nntpReply
	done    chan struct{}
	// transfers maps a Message-ID to the completion of this session's latest
	// unfinished transfer of it, so a repeated ID waits for the earlier one
	// and is then refused as known instead of colliding with its
	// reservation. Each transfer removes its own entry when it finishes.
	mu        sync.Mutex
	transfers map[string]chan struct{}
	// checking is held while a control message of the session waits for the
	// check of its signature or is checked.
	checking sync.Mutex
}

// checkApart is admission.Transfer.Apart for a transfer that holds one of the
// ingest workers. The check runs without the worker, which articles of all
// sessions need, and after the other checks of this session, so that no session
// fills the site's queue of checks.
func (p *replyPipeline) checkApart(workers chan struct{}, check func()) {
	<-workers
	p.checking.Lock()
	check()
	p.checking.Unlock()
	workers <- struct{}{}
}

func (s *nntpSession) pipeline() *replyPipeline {
	if s.pipe != nil {
		return s.pipe
	}
	pipe := &replyPipeline{
		replies:   make(chan chan nntpReply, nntpPipelineDepth),
		done:      make(chan struct{}),
		transfers: make(map[string]chan struct{}),
	}
	conn, admission := s.conn, s.service.admission
	go func() {
		defer close(pipe.done)
		out := bufio.NewWriterSize(conn, 16<<10)
		failed := false
		// After a write error or a closing reply, closing the connection
		// stops the session from reading articles it cannot acknowledge.
		fail := func() {
			failed = true
			_ = conn.Close()
		}
		for future := range pipe.replies {
			var reply nntpReply
			select {
			case reply = <-future:
			default:
				if !failed && out.Flush() != nil {
					fail()
				}
				reply = <-future
			}
			if failed {
				continue // Keep draining so every transfer can finish.
			}
			if err := reply.write(out); err != nil {
				fail()
				continue
			}
			// Count the reply before the client can see it.
			if !reply.since.IsZero() {
				admission.RecordReply(reply.command, reply.since)
			}
			if reply.close || len(pipe.replies) == 0 {
				if out.Flush() != nil {
					fail()
				}
			}
			if reply.close {
				fail()
			}
		}
		if !failed {
			_ = out.Flush()
		}
	}()
	s.pipe = pipe
	return pipe
}

// drainPipeline waits until every queued reply is written. Every other way of
// writing to the connection drains first, so replies never interleave.
func (s *nntpSession) drainPipeline() {
	if s.pipe == nil {
		return
	}
	close(s.pipe.replies)
	<-s.pipe.done
	s.pipe = nil
}

func (s *nntpSession) queueReply(reply nntpReply) {
	future := make(chan nntpReply, 1)
	future <- reply
	s.pipeline().replies <- future
}

// pipelineCheck answers CHECK in order with any pending TAKETHIS replies.
func (s *nntpSession) pipelineCheck(args string) (bool, error) {
	start := time.Now()
	id := strings.Trim(args, " \t")
	if !nntpwire.ValidMessageID(id) {
		s.queueReply(newReply(501, "Expected a Message-ID"))
		return false, nil
	}
	if !s.service.flow.BeginInbound(s.inbound, false) {
		s.queueReply(newReply(400, feedUnavailable).closing())
		return true, nil
	}
	disposition, _ := s.service.admission.Offer(s.service.ctx, id, false)
	reply := newReply(238, id)
	switch disposition {
	case counters.TransferRefused:
		reply = newReply(438, id)
	case counters.TransferDeferred:
		reply = newReply(431, id)
	}
	reply.command, reply.since = counters.CommandCHECK, start
	s.queueReply(reply)
	return false, nil
}

// pipelineTake reads one TAKETHIS article and files it on an ingest worker,
// so the session can read the next article meanwhile.
func (s *nntpSession) pipelineTake(args string) (bool, error) {
	id := strings.Trim(args, " \t")
	if !nntpwire.ValidMessageID(id) {
		if err := s.discardArticle(); err != nil {
			return true, err
		}
		s.queueReply(newReply(501, "Expected a Message-ID"))
		return false, nil
	}
	flow := s.service.flow
	if !flow.BeginInbound(s.inbound, true) {
		s.queueReply(newReply(400, feedUnavailable).closing())
		return true, nil
	}
	admission := s.service.admission
	raw, err := nntpwire.ReadArticle(s.reader, admission.State().Articles.MaxBytes)
	var unread error // Why a whole article was not taken in.
	if errors.Is(err, nntpwire.ErrArticleTooLarge) || errors.Is(err, nntpwire.ErrArticleFraming) {
		unread = err
	} else if err != nil {
		flow.FinishInbound(s.inbound)
		return true, err
	}
	read := time.Now()

	pipe := s.pipeline()
	future := make(chan nntpReply, 1)
	pipe.replies <- future
	finished := make(chan struct{})
	pipe.mu.Lock()
	earlier := pipe.transfers[id]
	pipe.transfers[id] = finished
	pipe.mu.Unlock()
	ctx, transfer, link, workers := s.service.ctx, s.transfer(), s.inbound, s.service.ingest
	transfer.Apart = func(check func()) { pipe.checkApart(workers, check) }
	go func() {
		defer func() {
			pipe.mu.Lock()
			if pipe.transfers[id] == finished {
				delete(pipe.transfers, id)
			}
			pipe.mu.Unlock()
			close(finished)
		}()
		if earlier != nil {
			<-earlier
		}
		workers <- struct{}{}
		reply := takeReply(id, func() (counters.TransferDisposition, bool, error) {
			if unread != nil {
				admission.RejectUnoffered(ctx, id, unread)
				return counters.TransferRejected, false, unread
			}
			disposition, release, pending := admission.OfferTransfer(ctx, id, true)
			if disposition != counters.TransferWanted {
				return disposition, pending, errOfferPutOff
			}
			defer release()
			disposition, err := admission.File(ctx, transfer, id, raw)
			return disposition, false, err
		})
		<-workers
		flow.FinishInbound(link)
		reply.command, reply.since = counters.CommandTAKETHIS, read
		future <- reply
	}()
	return false, nil
}

// errOfferPutOff is the logged cause when gonn defers a TAKETHIS without looking
// at the article.
var errOfferPutOff = errors.New("the offer was put off")

func takeReply(id string, transfer func() (counters.TransferDisposition, bool, error)) nntpReply {
	disposition, pending, err := transfer()
	switch disposition {
	case counters.TransferAccepted, counters.TransferJunked, counters.TransferSpam:
		return newReply(239, id)
	case counters.TransferRefused, counters.TransferRejected:
		return newReply(439, id)
	case counters.TransferDeferred:
		if pending {
			// Another feed is transferring this article now. Refusing this
			// copy keeps the session open. If that transfer fails, its
			// sender retries it.
			return newReply(439, id)
		}
		slog.Log(context.Background(), deferredLevel(err), "streaming article transfer deferred", "message-id", id, "error", err)
		return newReply(400, "Article transfer temporarily unavailable").closing()
	default:
		slog.Warn("streaming article transfer failed", "message-id", id, "error", err)
		return newReply(400, "Article transfer temporarily unavailable").closing()
	}
}
