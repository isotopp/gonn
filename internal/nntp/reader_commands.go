package nntp

import (
	"context"
	"errors"
	"io"
	"net"
	"time"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/nntpwire"
)

// readerCommandGroups are the groups in which the commands of newsreaders are counted.
// All others are counters.ReaderOther, since a client can send any word.
var readerCommandGroups = map[string]counters.ReaderCommand{
	"ARTICLE": counters.ReaderArticle, "BODY": counters.ReaderArticle, "HEAD": counters.ReaderArticle, "STAT": counters.ReaderArticle,
	"OVER": counters.ReaderOverview, "XOVER": counters.ReaderOverview, "HDR": counters.ReaderOverview, "XHDR": counters.ReaderOverview,
	"XPAT":  counters.ReaderSearch,
	"LIST":  counters.ReaderList,
	"GROUP": counters.ReaderGroup, "LISTGROUP": counters.ReaderGroup, "NEXT": counters.ReaderGroup, "LAST": counters.ReaderGroup,
	"NEWNEWS": counters.ReaderNews, "NEWGROUPS": counters.ReaderNews,
	"POST": counters.ReaderPost,
}

// counted runs a command, and counts it if it is one of a reader who has logged in.
func (s *nntpSession) counted(command, args string) (bool, error) {
	if s.mode != readerMode || !s.authenticated() {
		return s.command(command, args)
	}
	s.result = counters.ReaderOK
	began := time.Now()
	stop, err := s.command(command, args)
	group, found := readerCommandGroups[command]
	if !found {
		group = counters.ReaderOther
	}
	s.service.readerCommands.Record(group, readerResult(s.result, err), time.Since(began))
	return stop, err
}

// readerResult is what became of a command that ended with err, and whose replies said
// replied. An error ends the session, so it came before the whole answer.
func readerResult(replied counters.ReaderResult, err error) counters.ReaderResult {
	if replied != counters.ReaderOK || err == nil || errors.Is(err, nntpwire.ErrArticleEnd) {
		return replied
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return counters.ReaderFailed // gonn took too long, and not the client.
	}
	if _, network := errors.AsType[net.Error](err); network || errors.Is(err, context.Canceled) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.ErrClosedPipe) || errors.Is(err, net.ErrClosed) {
		return counters.ReaderAborted
	}
	return counters.ReaderFailed
}

// unable sends a reply that says that gonn could not do what the command asks, though
// another time it may. For a 403 that is a fault of gonn, reply is enough.
func (s *nntpSession) unable(why counters.ReaderResult, code int, text string) error {
	s.result = why
	return s.reply(code, text)
}

// brokeOff counts an article that the peer began to send, and did not end. That gonn
// itself ends the session does not count.
func (s *nntpSession) brokeOff() {
	if s.ctx.Err() == nil {
		s.service.brokenOff.Add(s.transfer().Peer)
	}
}

// BrokenOff returns how many articles the peer began to send and did not end, since the
// start.
func (s *Service) BrokenOff(peer string) int64 { return s.brokenOff.Of(peer) }
