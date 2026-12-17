package nntp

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
	"gonn/internal/postlimit"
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
	read := time.Now()
	// answer times the reply from the end of the article. It is counted
	// before the client can see it.
	answer := func(code int, text string) error {
		s.service.admission.RecordPost(read)
		return s.reply(code, text)
	}
	if errors.Is(err, nntpwire.ErrArticleTooLarge) || errors.Is(err, nntpwire.ErrArticleFraming) {
		return answer(441, "Posting failed: "+err.Error())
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
	incoming, committed, submitted, err := s.service.commitReaderPost(ctx, s.readerIdentity, raw, trace)
	if submitted != nil {
		return s.forwardPost(submitted)
	}
	if committed.Result != counters.TransferAccepted {
		if committed.Result == counters.TransferDeferred {
			slog.Warn("local post deferred", "error", err)
			return answer(441, "Posting temporarily unavailable")
		}
		return answer(441, "Posting failed: "+err.Error())
	}
	s.service.admission.Finish(ctx, incoming, committed)
	// The post is committed and its deliveries are queued. A local post
	// exists nowhere else, so it is confirmed only once a sync round has
	// written it out (ADR 0001 of the durability epic). If the round
	// fails, the post stays filed and may become durable in a later round,
	// but the reader is not told it was received.
	if s.service.syncNow != nil {
		if err := s.service.syncNow(ctx); err != nil {
			slog.Warn("local post not synced", "message-id", incoming.Parsed.MessageID, "error", err)
			return answer(441, "Posting temporarily unavailable")
		}
	}
	return answer(240, "Article received "+incoming.Parsed.MessageID)
}

// commitReaderPost checks a post and files it, or, if it needs a
// moderator's approval, returns what is needed to mail it. It keeps the
// post policy stable through filing: HoldPosts waits for it. Storage uses
// its own write gate, and other requests can take the control mutex while
// the article is written. The caller mails a submission without the lock.
func (s *Service) commitReaderPost(ctx context.Context, identity readerIdentity, raw []byte, trace article.PostingTrace) (admission.Article, admission.Committed, *moderatorMail, error) {
	refuse := func(result counters.TransferDisposition, err error) (admission.Article, admission.Committed, *moderatorMail, error) {
		return admission.Article{}, admission.Committed{Result: result}, nil, err
	}
	leave, err := s.access.posts.Enter(ctx)
	if err != nil {
		return refuse(counters.TransferDeferred, err)
	}
	defer leave()
	settings := s.access.current()
	policy, allowed := settings.readerAccess(identity)
	trace.ComplaintsTo = settings.ComplaintsTo

	if !allowed {
		return refuse(counters.TransferRejected, errors.New("reader credentials are no longer valid"))
	}
	checked, disposition, err := s.admission.CheckPost(ctx, admission.Post{
		Raw: raw, AccountID: identity.accountID, Policy: policy, Moderates: settings.Readers[identity.username].moderates,
		PathIdentity: settings.PathIdentity, Trace: trace, State: s.admission.State(),
	})
	if err != nil {
		return refuse(disposition, err)
	}
	if checked.NeedsApproval() {
		mail, err := s.prepareModeratorMail(settings, identity, checked)
		if err != nil {
			return refuse(counters.TransferRejected, err)
		}
		return admission.Article{}, admission.Committed{}, mail, nil
	}
	reservation, err := s.reservePost(settings, identity, postlimit.Posts)
	if err != nil {
		return refuse(counters.TransferRejected, err)
	}
	incoming, committed, err := s.admission.FilePost(ctx, checked)
	if committed.Result != counters.TransferAccepted {
		reservation.Release()
	}
	return incoming, committed, nil, err
}

// reservePost takes a slot of each of kinds for a post of a logged-in
// reader, under the limits in settings. The caller releases the slots of a
// post that does not count. Its error is fit for the poster.
func (s *Service) reservePost(settings Settings, identity readerIdentity, kinds ...postlimit.Kind) (*postlimit.Reservation, error) {
	limits := settings.Readers[identity.username].postLimits(settings.PostLimits)
	reservation, err := s.posts.Reserve(identity.accountID, limits, kinds...)
	if exceeded, ok := errors.AsType[*postlimit.Exceeded](err); ok {
		s.admission.RecordPostOverLimit(exceeded.Kind)
	}
	return reservation, err
}
