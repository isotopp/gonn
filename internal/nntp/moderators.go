package nntp

import "context"

// listModerators answers LIST MODERATORS (RFC 6048 §2.4).
func (s *nntpSession) listModerators(_ context.Context, view readerView, args string) error {
	if args != "" {
		return s.reply(501, "LIST MODERATORS takes no argument")
	}
	if !view.moderators.IsSet() {
		return s.reply(503, "No moderators list")
	}
	return s.replyReaderArticleBlock(215, "Moderators list follows", []byte(view.moderators.Published()))
}
