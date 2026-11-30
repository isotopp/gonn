package main

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"gonn/internal/article"
	"gonn/internal/groups"
)

func (s *nntpSession) readerPost(args string) error {
	if strings.Trim(args, " \t") != "" {
		return s.reply(501, "POST takes no arguments")
	}
	deadline := time.Now().Add(nntpIdleTime)
	if err := s.conn.SetDeadline(deadline); err != nil {
		return err
	}
	ctx, cancel := context.WithDeadline(s.ctx, deadline)
	defer cancel()
	admission := s.service.admission
	maxBytes := admission.state().settings.MaxBytes
	if err := s.reply(340, "Send article"); err != nil {
		return err
	}
	raw, err := readNNTPArticle(s.reader, maxBytes)
	if errors.Is(err, errArticleTooLarge) || errors.Is(err, errArticleFraming) {
		return s.reply(441, "Posting failed: "+err.Error())
	}
	if err != nil {
		return err
	}

	incoming, committed, err := admission.commitReaderPost(ctx, s.readerIdentity, raw)
	if committed.result != transferAccepted {
		if committed.result == transferDeferred {
			slog.Warn("local post deferred", "error", err)
			return s.reply(441, "Posting temporarily unavailable")
		}
		return s.reply(441, "Posting failed: "+err.Error())
	}
	admission.finishArticle(ctx, incoming, committed)
	if committed.readied {
		admission.releaseReplacements(ctx)
	}
	return s.reply(240, "Article received "+incoming.parsed.MessageID)
}

// changesReaderPostPolicy identifies control operations that can change the
// account, catalogue, or site settings a post was authorized under.
func changesReaderPostPolicy(action string) bool {
	switch action {
	case "reload", "config.set", "group.add", "group.moderate", "group.remove",
		"controlmsg.approve", "user.add", "user.rotate", "user.groups",
		"user.enable", "user.disable", "user.remove":
		return true
	default:
		return false
	}
}

// Keep the post policy stable through filing. Storage uses its own write gate
// and other requests can take the control mutex while the article is written.
func (a *articleAdmission) commitReaderPost(ctx context.Context, identity readerIdentity, raw []byte) (admittedArticle, articleCommit, error) {
	s := a.server
	s.postPolicy.RLock()
	defer s.postPolicy.RUnlock()
	s.mu.Lock()
	policy, allowed := s.readerAccessLocked(identity)
	active := a.stateLocked()
	pathIdentity := s.cfg.PathIdentity
	s.mu.Unlock()

	reject := articleCommit{result: transferRejected}
	deferPost := articleCommit{result: transferDeferred}
	if !allowed {
		return admittedArticle{}, reject, errors.New("reader credentials are no longer valid")
	}
	arrived := a.now()
	raw, parsed, err := article.InjectPost(raw, pathIdentity, arrived)
	if err != nil {
		return admittedArticle{}, reject, err
	}
	if err := active.settings.validateArticle(len(raw), parsed.PostedAt, arrived); err != nil {
		return admittedArticle{}, reject, err
	}
	if len(parsed.Newsgroups) > active.settings.CrosspostLimit {
		return admittedArticle{}, reject, errors.New("post exceeds the crosspost limit")
	}
	for _, name := range parsed.Newsgroups {
		group, carried := active.groups.Lookup(name)
		if !carried || !policy.Match(name) || group.Moderated {
			return admittedArticle{}, reject, errors.New("posting is prohibited in one or more destinations")
		}
	}
	destination, found := groups.SelectStorageDestination(active.storage.rules, parsed.Newsgroups)
	if !found {
		return admittedArticle{}, deferPost, errors.New("article storage has no matching rule")
	}
	if destination == "trash" {
		return admittedArticle{}, reject, errors.New("post has no retaining storage destination")
	}
	disposition, release := a.offer(ctx, parsed.MessageID, true)
	switch disposition {
	case transferRefused:
		return admittedArticle{}, reject, errors.New("Message-ID is already known")
	case transferDeferred:
		return admittedArticle{}, deferPost, errors.New("Message-ID cannot currently be reserved")
	}
	defer release()
	incoming := admittedArticle{parsed: parsed, raw: raw, arrived: arrived, filed: parsed.Newsgroups, destination: destination}
	committed, err := a.commitArticle(ctx, active, incoming, arrived, false)
	return incoming, committed, err
}
