package nntp

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"gonn/internal/admission"
	"gonn/internal/article"
	"gonn/internal/groups"
	"gonn/internal/moderators"
	"gonn/internal/postlimit"
	"gonn/internal/submission"
)

// moderatorMail is a reader's post for a moderator, with all that mailing it
// needs, read together under the post lock. Nothing in it changes when the
// settings do.
type moderatorMail struct {
	accountID string
	post      article.Proto
	group     groups.Group
	settings  submission.Settings
	to        string
	// unsendable says why the post cannot be mailed at all. Such a post has
	// no reservation, since it does not count for the limits.
	unsendable  error
	reservation *postlimit.Reservation
}

// moderatorAddress returns the address posts to a moderated group are
// mailed to. Its error says why this site cannot forward them, and wraps
// submission.ErrOff when mail is off.
func (s Settings) moderatorAddress(group string) (string, error) {
	if !s.Mail.Enabled() {
		return "", submission.ErrOff
	}
	return s.Moderators.Address(group)
}

// groupStatus is a group's status field in LIST ACTIVE (RFC 3977 §7.6.3):
// y, m for a moderated group whose posts this site can forward, or n for
// any other moderated group, to which readers cannot post.
func (s Settings) groupStatus(group groups.Group) string {
	if !group.Moderated {
		return "y"
	}
	if _, err := s.moderatorAddress(group.Name); err != nil {
		return "n"
	}
	return "m"
}

// prepareModeratorMail requires the post lock. It collects what mailing the
// post needs and reserves the slots of both post limits. Its error is fit
// for the poster, and means that the account is over a limit.
func (s *Service) prepareModeratorMail(settings Settings, identity readerIdentity, checked admission.CheckedPost) (*moderatorMail, error) {
	mail := &moderatorMail{accountID: identity.accountID, post: checked.Proto, group: checked.Moderated, settings: settings.Mail}
	if mail.to, mail.unsendable = settings.moderatorAddress(mail.group.Name); mail.unsendable != nil {
		return mail, nil
	}
	var err error
	mail.reservation, err = s.reservePost(settings, identity, postlimit.Posts, postlimit.Moderated)
	return mail, err
}

// forwardPost mails a post to its moderator and answers the reader. The mail
// has its own time limit, so the time the upload took does not shorten it,
// and the session's deadline starts again for the reply. The session does
// not read meanwhile, so a reader who disconnects does not stop the mail;
// the end of the session's context, as at a shutdown, does at once.
func (s *nntpSession) forwardPost(mail *moderatorMail) error {
	err := s.service.sendToModerator(s.ctx, mail)
	if deadlineErr := s.conn.SetDeadline(time.Now().Add(nntpIdleTime)); deadlineErr != nil {
		return deadlineErr
	}
	if err != nil {
		return s.reply(441, "Posting failed: "+forwardFailure(err, mail.group.Name))
	}
	return s.reply(240, "Article sent to the moderator for approval "+mail.post.Parsed.MessageID)
}

// sendToModerator mails the post, and counts and logs the outcome. It is
// called without the post lock, and holds no lock while the mail server
// works.
func (s *Service) sendToModerator(ctx context.Context, mail *moderatorMail) error {
	err := mail.unsendable
	if err == nil {
		text := moderators.Mail(mail.group, mail.settings.From, mail.to, mail.post.Raw, mail.post.Parsed.Headers, s.admission.Now())
		err = s.submitter.Send(ctx, mail.settings, mail.to, text)
	}
	log := slog.With("account", mail.accountID, "group", mail.group.Name, "message-id", mail.post.Parsed.MessageID)
	if err == nil {
		s.admission.RecordForwarded()
		log.Info("post sent to the moderator")
		return nil
	}
	step := submission.StepPrepare
	if failed, ok := errors.AsType[*submission.Error](err); ok {
		step = failed.Step
	}
	// A post that fails before the mail server is asked did not count as
	// an attempt.
	if step == submission.StepPrepare && mail.reservation != nil {
		mail.reservation.Release()
	}
	s.admission.RecordForwardFailed(step)
	if mail.unsendable == nil || s.logUnsendable() {
		log.Warn("post not sent to the moderator", "step", string(step), "error", err)
	}
	return err
}

// logUnsendable reports whether to log a post that cannot be mailed at all.
// The post limits do not bound such posts, so one a minute is logged; the
// counter has them all.
func (s *Service) logUnsendable() bool {
	now, last := time.Now().UnixNano(), s.unsendableLogged.Load()
	return now-last >= int64(time.Minute) && s.unsendableLogged.CompareAndSwap(last, now)
}

// forwardFailure tells the reader what kind of failure err is. The mail
// server's name and replies are only for the log.
func forwardFailure(err error, group string) string {
	if errors.Is(err, submission.ErrOff) {
		return "this site does not send mail to moderators"
	}
	failed, ok := errors.AsType[*submission.Error](err)
	switch {
	case !ok:
		return "this site has no moderator address for " + group
	case failed.MaybeSent:
		return "the mail server did not confirm the post; the moderator may have got it"
	case errors.Is(err, submission.ErrEightBit):
		return "the mail server does not take 8-bit text, and the post has some"
	case errors.Is(err, context.DeadlineExceeded):
		return "the mail server did not answer in time; try again later"
	}
	switch failed.Step {
	case submission.StepPrepare:
		return "the post cannot be sent by mail"
	case submission.StepWait, submission.StepConnect:
		return "the mail server cannot be reached; try again later"
	case submission.StepTLS, submission.StepLogin:
		return "the mail server cannot be used; try again later"
	}
	return "the mail server did not take the post"
}
