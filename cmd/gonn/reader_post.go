package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"strings"
	"time"

	"gonn/internal/admission"
	"gonn/internal/article"
	"gonn/internal/counters"
	"gonn/internal/nntpwire"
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
	maxBytes := s.service.admission.State().Articles.MaxBytes
	if err := s.reply(340, "Send article"); err != nil {
		return err
	}
	raw, err := nntpwire.ReadArticle(s.reader, maxBytes)
	if errors.Is(err, nntpwire.ErrArticleTooLarge) || errors.Is(err, nntpwire.ErrArticleFraming) {
		return s.reply(441, "Posting failed: "+err.Error())
	}
	if err != nil {
		return err
	}

	// Resolve the connection peer before taking the post policy lock. A slow
	// reverse lookup falls back to the address without blocking config changes.
	var trace article.PostingTrace
	if remote, ok := s.conn.RemoteAddr().(*net.TCPAddr); ok {
		trace.ClientIP = remote.AddrPort().Addr().Unmap().WithZone("")
		lookupCtx, cancelLookup := context.WithTimeout(ctx, time.Second)
		trace.ReverseNames, _ = net.DefaultResolver.LookupAddr(lookupCtx, trace.ClientIP.String())
		cancelLookup()
	}
	incoming, committed, err := s.service.control.commitReaderPost(ctx, s.readerIdentity, raw, trace)
	if committed.Result != counters.TransferAccepted {
		if committed.Result == counters.TransferDeferred {
			slog.Warn("local post deferred", "error", err)
			return s.reply(441, "Posting temporarily unavailable")
		}
		return s.reply(441, "Posting failed: "+err.Error())
	}
	s.service.admission.Finish(ctx, incoming, committed)
	return s.reply(240, "Article received "+incoming.Parsed.MessageID)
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
func (s *controlServer) commitReaderPost(ctx context.Context, identity readerIdentity, raw []byte, trace article.PostingTrace) (admission.Article, admission.Committed, error) {
	s.postPolicy.RLock()
	defer s.postPolicy.RUnlock()
	s.mu.Lock()
	policy, allowed := s.readerAccessLocked(identity)
	active := s.admission.State()
	pathIdentity := s.cfg.PathIdentity
	trace.ComplaintsTo = s.cfg.MailComplaintsTo
	s.mu.Unlock()

	if !allowed {
		return admission.Article{}, admission.Committed{Result: counters.TransferRejected}, errors.New("reader credentials are no longer valid")
	}
	return s.admission.FilePost(ctx, admission.Post{
		Raw: raw, AccountID: identity.accountID, Policy: policy, PathIdentity: pathIdentity, Trace: trace, State: active,
	})
}
