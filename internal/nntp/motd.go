package nntp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"gonn/internal/sitefile"
)

const (
	// MotdFile is the file in the site directory that holds the message
	// of the day.
	MotdFile = "motd.txt"
	// MaxMotdBytes bounds the message of the day, as the file holds it.
	MaxMotdBytes = 64 << 10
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
	if len(data) > MaxMotdBytes {
		return Motd{}, fmt.Errorf("the message of the day is %d bytes, more than %d", len(data), MaxMotdBytes)
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.SplitAfter(text, "\n")
	for i, line := range lines {
		line = strings.TrimSuffix(line, "\n")
		if !utf8.ValidString(line) {
			return Motd{}, fmt.Errorf("line %d of the message of the day is not valid UTF-8", i+1)
		}
		for _, r := range line {
			if r != '\t' && unicode.IsControl(r) {
				return Motd{}, fmt.Errorf("line %d of the message of the day has the control character %U", i+1, r)
			}
		}
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return Motd{text: text, set: true}, nil
}

// LoadMotd reads the site's motd.txt. Without the file there is no
// message.
func LoadMotd(site string) (Motd, error) {
	path := sitefile.Path(site, MotdFile)
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return Motd{}, nil
	}
	if err != nil {
		return Motd{}, err
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil {
		return Motd{}, err
	} else if !info.Mode().IsRegular() {
		return Motd{}, fmt.Errorf("%s must be a regular file", path)
	}
	data, err := io.ReadAll(io.LimitReader(file, MaxMotdBytes+1))
	if err != nil {
		return Motd{}, err
	}
	if len(data) > MaxMotdBytes {
		return Motd{}, fmt.Errorf("%s: the message of the day is more than %d bytes", path, MaxMotdBytes)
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
