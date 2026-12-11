package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"time"

	"gonn/internal/article"
	"gonn/internal/counters"
	"gonn/internal/groups"
	"gonn/internal/metadata"
	"gonn/internal/nntpwire"
)

var (
	errReaderWithdrawalNotOwned = errors.New("target has no active ownership for this account")
	errReaderWithdrawalLookup   = errors.New("look up reader withdrawal key")
)

type readerWithdrawal struct {
	target string
	key    [32]byte
}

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
	incoming, committed, err := admission.commitReaderPost(ctx, s.readerIdentity, raw, trace)
	if committed.result != counters.TransferAccepted {
		if committed.result == counters.TransferDeferred {
			slog.Warn("local post deferred", "error", err)
			return s.reply(441, "Posting temporarily unavailable")
		}
		return s.reply(441, "Posting failed: "+err.Error())
	}
	admission.finishArticle(ctx, incoming, committed)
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
func (a *articleAdmission) commitReaderPost(ctx context.Context, identity readerIdentity, raw []byte, trace article.PostingTrace) (admittedArticle, articleCommit, error) {
	s := a.server
	s.postPolicy.RLock()
	defer s.postPolicy.RUnlock()
	s.mu.Lock()
	policy, allowed := s.readerAccessLocked(identity)
	active := a.stateLocked()
	pathIdentity := s.cfg.PathIdentity
	trace.ComplaintsTo = s.cfg.MailComplaintsTo
	s.mu.Unlock()

	reject := articleCommit{result: counters.TransferRejected}
	deferPost := articleCommit{result: counters.TransferDeferred}
	if !allowed {
		return admittedArticle{}, reject, errors.New("reader credentials are no longer valid")
	}
	arrived := a.now()
	var request *readerWithdrawal
	authorizeWithdrawal := func(target string) ([32]byte, error) {
		key, owned, err := a.history.OwnedPostKey(ctx, target, identity.accountID, arrived)
		if err != nil {
			return [32]byte{}, fmt.Errorf("%w: %w", errReaderWithdrawalLookup, err)
		}
		if !owned {
			return [32]byte{}, errReaderWithdrawalNotOwned
		}
		request = &readerWithdrawal{target: target, key: key}
		return key, nil
	}
	post, err := article.InjectPost(raw, pathIdentity, arrived, trace, identity.accountID, authorizeWithdrawal)
	if errors.Is(err, errReaderWithdrawalLookup) {
		return admittedArticle{}, deferPost, err
	}
	if err != nil {
		return admittedArticle{}, reject, err
	}
	parsed := post.Parsed
	if err := validateArticle(active.settings, len(post.Raw), parsed.PostedAt, arrived); err != nil {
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
	destination, found := groups.SelectStorageDestination(active.storage.Rules, parsed.Newsgroups)
	if !found {
		return admittedArticle{}, deferPost, errors.New("article storage has no matching rule")
	}
	if destination == "trash" {
		return admittedArticle{}, reject, errors.New("post has no retaining storage destination")
	}
	disposition, release := a.offer(ctx, parsed.MessageID, true)
	switch disposition {
	case counters.TransferRefused:
		return admittedArticle{}, reject, errors.New("Message-ID is already known")
	case counters.TransferDeferred:
		return admittedArticle{}, deferPost, errors.New("Message-ID cannot currently be reserved")
	}
	defer release()
	incoming := admittedArticle{
		parsed: parsed, raw: post.Raw, arrived: arrived, filed: parsed.Newsgroups, destination: destination,
		withdrawal: request,
		ownership: &metadata.PostOwnership{
			AccountID: identity.accountID, Key: post.Key,
			ExpiresAt: arrived.Add(active.settings.OwnerWithdrawalWindow),
		},
	}
	committed, err := a.commitArticle(ctx, active, incoming)
	return incoming, committed, err
}
