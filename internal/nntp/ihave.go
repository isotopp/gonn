package nntp

import (
	"cmp"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/nntpwire"
)

func (s *nntpSession) ihave(args string) error {
	id := strings.Trim(args, " \t")
	if !nntpwire.ValidMessageID(id) {
		return s.reply(501, "Expected a Message-ID")
	}
	disposition, release := s.service.admission.Offer(s.service.ctx, id, true)
	switch disposition {
	case counters.TransferRefused:
		if !article.ValidMessageID(id) {
			return s.reply(435, id+" Article not wanted")
		}
		return s.reply(435, "Article not wanted")
	case counters.TransferDeferred:
		return s.reply(436, "Article transfer deferred")
	}

	disposition, read, err := s.receiveIHAVE(id, release)
	if disposition != counters.TransferWanted {
		// Count the reply before the client can see it.
		s.service.admission.RecordReply(counters.CommandIHAVE, read)
	}
	switch disposition {
	case counters.TransferAccepted, counters.TransferJunked, counters.TransferSpam:
		return s.reply(235, "Article transferred")
	case counters.TransferRejected, counters.TransferRefused:
		// Refused: the article's Path already names this site.
		if replyErr := s.reply(437, "Article rejected: "+err.Error()); replyErr != nil {
			return replyErr
		}
		return sessionEnd(err)
	case counters.TransferDeferred:
		slog.Warn("article transfer deferred", "message-id", id, "error", err)
		return s.reply(436, "Article transfer deferred")
	default:
		return err
	}
}

// sessionEnd returns err, why an article was rejected, if the session must end
// after the reply for it: what follows may belong to the article, and must not run
// as commands. run then ends the session.
func sessionEnd(err error) error {
	if errors.Is(err, nntpwire.ErrArticleEnd) {
		return err
	}
	return nil
}

// receiveIHAVE reads an article and files it on an ingest worker. It also returns
// when the article had been read, from which its reply is timed.
func (s *nntpSession) receiveIHAVE(id string, release func()) (counters.TransferDisposition, time.Time, error) {
	defer release()
	if err := s.reply(335, "Send article"); err != nil {
		return counters.TransferWanted, time.Time{}, err
	}
	admission := s.service.admission
	raw, err := nntpwire.ReadArticle(s.reader, admission.State().Articles.MaxBytes)
	read := time.Now()
	rejected := errors.Is(err, nntpwire.ErrArticleTooLarge) || errors.Is(err, nntpwire.ErrArticleFraming)
	if err != nil && !rejected {
		s.brokeOff()
		return counters.TransferWanted, read, err // The sender has gone, so others may send it.
	}
	s.service.ingest <- struct{}{}
	defer func() { <-s.service.ingest }()
	if rejected {
		admission.RejectTransfer(s.service.ctx, id, err)
		return counters.TransferRejected, read, err
	}
	disposition, err := admission.File(s.service.ctx, s.transfer(), id, raw)
	return disposition, read, err
}

// transfer is where the session's articles come from: its peer, by login or by
// address, with the Path identities, its setting for the spam filter and the site's own identity of the
// current settings. A peer removed since then is known by its name only.
func (s *nntpSession) transfer() admission.Transfer {
	settings := s.service.access.current()
	name := cmp.Or(s.identity.Peer, s.legacy)
	transfer := admission.Transfer{Peer: name, Identities: []string{name}, PathIdentity: settings.PathIdentity}
	if peer, found := settings.Registry.Lookup(name); found {
		transfer.Identities, transfer.SpamReportOnly = peer.Identities(), peer.SpamReportOnly
	}
	return transfer
}
