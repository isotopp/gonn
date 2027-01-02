package reader

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/postlimit"
)

// Post is an article to post.
type Post struct {
	// Raw is the article with CRLF line ends, without dot stuffing.
	Raw []byte
	// Client is the address the post came from. It is named in the
	// article's Injection-Info; the zero Addr names none.
	Client netip.Addr
	// FileBy ends the checking and filing of the post. It does not shorten
	// the mail to a moderator, which has a time limit of its own. The zero
	// Time is no limit.
	FileBy time.Time
}

// Posted says what became of a post.
type Posted struct {
	MessageID string
	// ToModerator is set if the post needed a moderator's approval, and so
	// was mailed rather than filed. It is set too if that mail failed.
	ToModerator bool
}

// PostError is the error of a post that was not accepted. Its text is fit for
// the poster. What it wraps may not be, as it can name the mail server.
type PostError struct {
	// Temporary is set for a local failure that has nothing to do with the
	// post. Its text says no more than that; the cause is logged.
	Temporary bool

	text  string
	cause error
}

func (e *PostError) Error() string { return e.text }

// Unwrap returns the cause, such as a *postlimit.Exceeded.
func (e *PostError) Unwrap() error { return e.cause }

func refused(cause error) *PostError { return &PostError{text: cause.Error(), cause: cause} }

func unavailable(cause error) *PostError {
	return &PostError{Temporary: true, text: "posting temporarily unavailable", cause: cause}
}

// Post checks a post and files it, or mails it to the moderator of its group.
// It returns only when a filed post is on disk, or the mail server has taken
// the mail. Each error is a *PostError.
//
// The end of ctx ends both at once. A caller whose poster may go away should
// not let that end ctx, since the moderator's mail server may then have the
// post without gonn knowing.
func (s *Service) Post(ctx context.Context, identity Identity, post Post) (Posted, error) {
	received := time.Now()
	posted, mail, err := s.checkAndFile(ctx, identity, post)
	if mail != nil {
		if mail.unsendable == nil {
			// The moderator publishes it under the same Message-ID.
			s.noted(ctx, identity, mail.post.Proto.Parsed.MessageID)
		}
		posted = Posted{MessageID: mail.post.Proto.Parsed.MessageID, ToModerator: true}
		if err := s.sendToModerator(ctx, mail); err != nil {
			return posted, &PostError{text: forwardFailure(err, mail.post.Moderated.Name), cause: err}
		}
		return posted, nil
	}
	// Counted before the poster can see the answer.
	s.admission.RecordPost(received)
	if err != nil {
		return posted, err
	}
	return posted, nil
}

// NotePosts sets a function that is told of each post that was filed or goes
// to a moderator, over any interface, so that replies to it can be found
// later. Post calls it without a lock and waits for it, so it must end soon,
// also without an answer. It cannot refuse a post. ctx does not end with the
// poster's connection.
func (s *Service) NotePosts(note func(ctx context.Context, accountID, messageID string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notePost = note
}

func (s *Service) noted(ctx context.Context, identity Identity, messageID string) {
	s.mu.Lock()
	note := s.notePost
	s.mu.Unlock()
	if note != nil {
		note(context.WithoutCancel(ctx), identity.accountID, messageID)
	}
}

// Filed reports whether an article was filed under a Message-ID, also if it was
// cancelled or has expired since. Like Post, it returns only when the article is
// on disk. So a caller that gave a post its Message-ID can ask, after an
// unfinished attempt, whether the post has to be made again. A post that was
// mailed to a moderator is not filed. Each error is a *PostError.
func (s *Service) Filed(ctx context.Context, messageID string) (bool, error) {
	known, err := s.admission.Known(ctx, messageID)
	if err != nil {
		slog.Warn("look up local post", "message-id", messageID, "error", err)
		return false, unavailable(err)
	}
	if known && s.syncNow != nil {
		if err := s.syncNow(ctx); err != nil {
			slog.Warn("local post not synced", "message-id", messageID, "error", err)
			return false, unavailable(err)
		}
	}
	return known, nil
}

// MaxArticleBytes is the size of the largest article that is accepted now.
func (s *Service) MaxArticleBytes() int { return s.admission.State().Articles.MaxBytes }

// checkAndFile files a post, or returns what is needed to mail it.
func (s *Service) checkAndFile(ctx context.Context, identity Identity, post Post) (Posted, *moderatorMail, *PostError) {
	if !post.FileBy.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, post.FileBy)
		defer cancel()
	}
	// Resolve the client before taking the post policy lock. A slow reverse
	// lookup falls back to the address without blocking config changes.
	var trace article.PostingTrace
	if post.Client.IsValid() {
		trace.ClientIP = post.Client.Unmap().WithZone("")
		lookupCtx, cancelLookup := context.WithTimeout(ctx, time.Second)
		trace.ReverseNames, _ = net.DefaultResolver.LookupAddr(lookupCtx, trace.ClientIP.String())
		cancelLookup()
	}
	incoming, committed, submitted, err := s.commitPost(ctx, identity, post.Raw, trace)
	if submitted != nil {
		return Posted{}, submitted, nil
	}
	if committed.Result != counters.TransferAccepted {
		if committed.Result == counters.TransferDeferred {
			slog.Warn("local post deferred", "account", identity.accountID, "error", err)
			return Posted{}, nil, unavailable(err)
		}
		return Posted{}, nil, refused(err)
	}
	s.admission.Finish(ctx, incoming, committed)
	s.noted(ctx, identity, incoming.Parsed.MessageID)
	// The post is committed and its deliveries are queued. A local post
	// exists nowhere else, so it is confirmed only once a sync round has
	// written it out (ADR 0001 of the durability epic). If the round
	// fails, the post stays filed and may become durable in a later round,
	// but the reader is not told it was received.
	if s.syncNow != nil {
		if err := s.syncNow(ctx); err != nil {
			slog.Warn("local post not synced", "message-id", incoming.Parsed.MessageID, "error", err)
			return Posted{}, nil, unavailable(err)
		}
	}
	return Posted{MessageID: incoming.Parsed.MessageID}, nil, nil
}

// commitPost checks a post and files it, or, if it needs a
// moderator's approval, returns what is needed to mail it. It keeps the
// post policy stable through filing: HoldPosts waits for it. Storage uses
// its own write gate, and other requests can take the control mutex while
// the article is written. The caller mails a submission without the lock.
func (s *Service) commitPost(ctx context.Context, identity Identity, raw []byte, trace article.PostingTrace) (admission.Article, admission.Committed, *moderatorMail, error) {
	refuse := func(result counters.TransferDisposition, err error) (admission.Article, admission.Committed, *moderatorMail, error) {
		return admission.Article{}, admission.Committed{Result: result}, nil, err
	}
	leave, err := s.posts.Enter(ctx)
	if err != nil {
		return refuse(counters.TransferDeferred, err)
	}
	defer leave()
	settings := s.current()
	account, allowed := settings.account(identity)
	trace.ComplaintsTo = settings.ComplaintsTo

	if !allowed {
		return refuse(counters.TransferRejected, errors.New("reader credentials are no longer valid"))
	}
	checked, disposition, err := s.admission.CheckPost(ctx, admission.Post{
		Raw: raw, AccountID: identity.accountID, Account: identity.username, Policy: account.policy, Moderates: account.moderates,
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
func (s *Service) reservePost(settings Settings, identity Identity, kinds ...postlimit.Kind) (*postlimit.Reservation, error) {
	limits := settings.Accounts[identity.username].postLimits(settings.PostLimits)
	reservation, err := s.counter.Reserve(identity.accountID, limits, kinds...)
	if exceeded, ok := errors.AsType[*postlimit.Exceeded](err); ok {
		s.admission.RecordPostOverLimit(exceeded.Kind)
	}
	return reservation, err
}
