package nntp

import (
	"context"

	"github.com/isotopp/gonn/internal/reader"
)

// listMotd answers LIST MOTD (RFC 6048 §2.5).
func (s *nntpSession) listMotd(_ context.Context, view *reader.View, args string) error {
	if args != "" {
		return s.reply(501, "LIST MOTD takes no argument")
	}
	motd := view.Motd()
	if !motd.IsSet() {
		return s.reply(503, "No message of the day")
	}
	// The block writer ends each line in CRLF and stuffs leading dots.
	return s.replyReaderArticleBlock(215, "Message of the day follows", []byte(motd.Text()))
}
