package nntp

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/textproto"
	"strings"

	"gonn/internal/articles"
	"gonn/internal/nntpwire"
	"gonn/internal/reader"
)

// retrieveArticle answers ARTICLE, HEAD, BODY and STAT of RFC 3977 §6.2
// over the groups of the view. On transit the session has no group, so
// only the Message-ID form finds an article.
func (s *nntpSession) retrieveArticle(ctx context.Context, view *reader.View, command, args string) error {
	args = strings.Trim(args, " \t")
	byID := nntpwire.ValidMessageID(args)
	var number int64
	unavailableCode, unavailableText := 430, "No article with that Message-ID"
	var found reader.Article
	var err error
	if byID {
		found, err = view.Article(ctx, args)
	} else {
		var valid bool
		if number, valid = parseReaderNumber(args); args != "" && !valid {
			return s.reply(501, "Expected an article number or Message-ID")
		}
		group, selected := view.Group(s.readerGroup)
		if !selected {
			return s.reply(412, "No newsgroup selected")
		}
		unavailableCode, unavailableText = 423, "No article with that number"
		if args == "" {
			number = s.readerArticle
			unavailableCode, unavailableText = 420, "Current article number is invalid"
			if number == 0 {
				return s.reply(unavailableCode, unavailableText)
			}
		}
		found, err = group.Article(ctx, number)
	}
	if errors.Is(err, reader.ErrNoArticle) {
		return s.reply(unavailableCode, unavailableText)
	}
	if err != nil {
		return s.reply(403, "Article temporarily unavailable")
	}
	_, body, ok := bytes.Cut(found.Raw, []byte("\r\n\r\n"))
	if !ok {
		return s.reply(403, "Article temporarily unavailable")
	}
	if !byID && args != "" {
		s.readerArticle = number
	}
	result := fmt.Sprintf("%d %s", number, found.MessageID)
	switch command {
	case "STAT":
		return s.reply(223, result+" Article exists")
	case "BODY":
		return s.replyReaderArticleBlock(222, result+" Body follows", body)
	case "HEAD":
		return s.replyReaderArticleBlock(221, result+" Headers follow", found.Header())
	default: // ARTICLE
		return s.replyReaderArticleBlock(220, result+" Article follows", found.Header(), []byte("\r\n"), body)
	}
}

func (s *nntpSession) replyReaderArticleBlock(code int, result string, first []byte, rest ...[]byte) error {
	if err := s.reply(code, result); err != nil {
		return err
	}
	output := bufio.NewWriter(s.conn)
	if len(first) == 0 && len(rest) == 0 {
		return finishReaderBlock(output)
	}
	dot := textproto.NewWriter(output).DotWriter()
	if _, err := dot.Write(first); err != nil {
		return err
	}
	for _, part := range rest {
		if _, err := dot.Write(part); err != nil {
			return err
		}
	}
	return dot.Close()
}

// date answers DATE of RFC 3977 §7.1 with the time of admission's clock,
// the one arrival times are taken from, in UTC.
func (s *nntpSession) date(_, args string) (bool, error) {
	if strings.Trim(args, " \t") != "" {
		return false, s.reply(501, "DATE takes no arguments")
	}
	return false, s.reply(111, s.service.admission.Now().UTC().Format("20060102150405"))
}

// moveArticle answers NEXT and LAST of RFC 3977 §6.1.3 and §6.1.4: the
// current article moves to the next higher or lower existing article of
// the selected group. A current article withdrawn since it was selected
// is still the place to move from. On an error the group and the current
// article do not change.
func (s *nntpSession) moveArticle(ctx context.Context, view *reader.View, command, args string) error {
	if strings.Trim(args, " \t") != "" {
		return s.reply(501, command+" takes no arguments")
	}
	group, selected := view.Group(s.readerGroup)
	if !selected {
		return s.reply(412, "No newsgroup selected")
	}
	if s.readerArticle == 0 {
		return s.reply(420, "Current article number is invalid")
	}
	var found articles.GroupArticle
	var ok bool
	var err error
	if command == "NEXT" {
		found, ok, err = group.Next(ctx, s.readerArticle)
	} else {
		found, ok, err = group.Previous(ctx, s.readerArticle)
	}
	switch {
	case err != nil:
		return s.reply(403, "Article temporarily unavailable")
	case !ok && command == "NEXT":
		return s.reply(421, "No next article in this group")
	case !ok:
		return s.reply(422, "No previous article in this group")
	}
	s.readerArticle = found.Number
	return s.reply(223, fmt.Sprintf("%d %s Article found", found.Number, found.MessageID))
}
