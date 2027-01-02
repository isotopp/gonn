package nntp

import (
	"context"

	"github.com/isotopp/gonn/internal/reader"
)

// listModerators answers LIST MODERATORS (RFC 6048 §2.4).
func (s *nntpSession) listModerators(_ context.Context, view *reader.View, args string) error {
	if args != "" {
		return s.reply(501, "LIST MODERATORS takes no argument")
	}
	list := view.Moderators()
	if !list.IsSet() {
		return s.reply(503, "No moderators list")
	}
	return s.replyReaderArticleBlock(215, "Moderators list follows", []byte(list.Published()))
}
