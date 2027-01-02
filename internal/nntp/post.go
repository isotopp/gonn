package nntp

import (
	"errors"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/nntpwire"
	"github.com/isotopp/gonn/internal/reader"
)

func (s *nntpSession) readerPost(args string) error {
	if strings.Trim(args, " \t") != "" {
		return s.reply(501, "POST takes no arguments")
	}
	deadline := time.Now().Add(nntpIdleTime)
	if err := s.conn.SetDeadline(deadline); err != nil {
		return err
	}
	maxBytes := s.service.admission.State().Articles.MaxBytes
	if err := s.reply(340, "Send article"); err != nil {
		return err
	}
	raw, err := nntpwire.ReadArticle(s.reader, maxBytes)
	read := time.Now()
	if errors.Is(err, nntpwire.ErrArticleTooLarge) || errors.Is(err, nntpwire.ErrArticleFraming) {
		// The reply is counted before the client can see it, as the reader
		// core does for the replies below.
		s.service.admission.RecordPost(read)
		if replyErr := s.reply(441, "Posting failed: "+err.Error()); replyErr != nil {
			return replyErr
		}
		return sessionEnd(err)
	}
	if err != nil {
		return err
	}
	// A mail to a moderator may take longer than the deadline. The session
	// does not read meanwhile, so a reader who disconnects does not stop the
	// mail; the end of the session's context, as at a shutdown, does at once.
	posted, err := s.service.readers.Post(s.ctx, s.readerIdentity, reader.Post{
		Raw: raw, Client: remoteAddr(s.conn.RemoteAddr()), FileBy: deadline,
	})
	if posted.ToModerator {
		if err := s.conn.SetDeadline(time.Now().Add(nntpIdleTime)); err != nil {
			return err
		}
	}
	switch {
	case err != nil:
		if refused, ok := errors.AsType[*reader.PostError](err); ok && refused.Temporary {
			return s.unable(counters.ReaderFailed, 441, "Posting temporarily unavailable")
		}
		return s.reply(441, "Posting failed: "+err.Error())
	case posted.ToModerator:
		return s.reply(240, "Article sent to the moderator for approval "+posted.MessageID)
	default:
		return s.reply(240, "Article received "+posted.MessageID)
	}
}
