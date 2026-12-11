package main

import (
	"errors"
	"log/slog"
	"strings"

	"gonn/internal/article"
	"gonn/internal/counters"
	"gonn/internal/nntpwire"
)

func (s *nntpSession) ihave(args string) error {
	id := strings.Trim(args, " \t")
	if !article.ValidMessageID(id) {
		return s.reply(501, "Expected a Message-ID")
	}
	disposition, release := s.service.admission.Offer(s.service.ctx, id, true)
	switch disposition {
	case counters.TransferRefused:
		return s.reply(435, "Article not wanted")
	case counters.TransferDeferred:
		return s.reply(436, "Article transfer deferred")
	}

	disposition, err := s.receiveIHAVE(id, release)
	switch disposition {
	case counters.TransferAccepted:
		return s.reply(235, "Article transferred")
	case counters.TransferRejected:
		return s.reply(437, "Article rejected: "+err.Error())
	case counters.TransferDeferred:
		slog.Warn("article transfer deferred", "message-id", id, "error", err)
		return s.reply(436, "Article transfer deferred")
	default:
		return err
	}
}

func (s *nntpSession) discardArticle() error {
	_, err := nntpwire.ReadArticle(s.reader, 0)
	if errors.Is(err, nntpwire.ErrArticleTooLarge) || errors.Is(err, nntpwire.ErrArticleFraming) {
		return nil // The terminator was consumed despite rejection.
	}
	return err
}

func (s *nntpSession) receiveIHAVE(id string, release func()) (counters.TransferDisposition, error) {
	defer release()
	if err := s.reply(335, "Send article"); err != nil {
		return counters.TransferWanted, err
	}
	return s.receiveArticle(id)
}

func (s *nntpSession) receiveArticle(id string) (counters.TransferDisposition, error) {
	admission := s.service.admission
	raw, err := nntpwire.ReadArticle(s.reader, admission.State().Articles.MaxBytes)
	if errors.Is(err, nntpwire.ErrArticleTooLarge) || errors.Is(err, nntpwire.ErrArticleFraming) {
		return counters.TransferRejected, err
	}
	if err != nil {
		return counters.TransferWanted, err
	}
	return admission.File(s.service.ctx, s.identity.Peer, id, raw)
}
