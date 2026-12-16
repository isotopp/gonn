package nntp

import (
	"context"
	"fmt"
	"path/filepath"

	"gonn/internal/sitefile"
)

const (
	// MotdFile is the file in the nnrp directory that holds the message
	// of the day.
	MotdFile = "motd.txt"
	// MaxMotdBytes bounds the message of the day, as the file holds it.
	MaxMotdBytes = 64 << 10

	motdName = "message of the day"
)

// Motd is the message of the day that LIST MOTD gives (RFC 6048 §2.5).
// The zero Motd is no message, which is not the same as an empty one.
type Motd struct {
	text string
	set  bool
}

// ParseMotd checks a message of the day as motd.txt holds it: UTF-8, no
// control characters but TAB and line ends, at most MaxMotdBytes. A CRLF
// line end is read as LF, and a last line without a line end gets one.
func ParseMotd(data []byte) (Motd, error) {
	text, err := sitefile.ParseText(motdName, MaxMotdBytes, data)
	if err != nil {
		return Motd{}, err
	}
	return Motd{text: text, set: true}, nil
}

// LoadMotd reads motd.txt in the nnrp directory dir. Without the file
// there is no message.
func LoadMotd(dir string) (Motd, error) {
	path := filepath.Join(dir, MotdFile)
	data, found, err := sitefile.ReadText(path, motdName, MaxMotdBytes)
	if err != nil || !found {
		return Motd{}, err
	}
	motd, err := ParseMotd(data)
	if err != nil {
		return Motd{}, fmt.Errorf("%s: %w", path, err)
	}
	return motd, nil
}

// IsSet reports whether there is a message, which may be empty.
func (m Motd) IsSet() bool { return m.set }

// Text is the message with each line ended by LF, as motd.txt holds it.
func (m Motd) Text() string { return m.text }

// listMotd answers LIST MOTD (RFC 6048 §2.5).
func (s *nntpSession) listMotd(_ context.Context, view readerView, args string) error {
	if args != "" {
		return s.reply(501, "LIST MOTD takes no argument")
	}
	if !view.motd.set {
		return s.reply(503, "No message of the day")
	}
	// The block writer ends each line in CRLF and stuffs leading dots.
	return s.replyReaderArticleBlock(215, "Message of the day follows", []byte(view.motd.text))
}
