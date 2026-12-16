package nntp

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"gonn/internal/article"
	"gonn/internal/articles"
	"gonn/internal/nntpwire"
	"gonn/internal/reader"
)

var overviewField = strings.NewReplacer("\t", " ", "\r", " ", "\n", " ", "\x00", " ")

// headerContents is the content of the first header called name in a raw
// header block, as OVER and HDR give it (RFC 3977 §8.3.2, §8.5.2): every
// CRLF pair removed, then each TAB, and any NUL, CR or LF left, made one
// space. It is empty without such a header.
//
// All other bytes stay. §3.6 makes a header line a name, a colon, a space,
// the content and a CRLF, and §8.5.2 omits only "the first space after the
// colon". So exactly one space goes, also when the line is folded before
// it, and any more blanks after it or at the end are content.
func headerContents(headers []byte, name string) string {
	for len(headers) > 0 {
		// The header ends at the first CRLF that no blank follows.
		end := 0
		for {
			next := bytes.Index(headers[end:], []byte("\r\n"))
			if next < 0 {
				end = len(headers)
				break
			}
			end += next
			if end+2 == len(headers) || headers[end+2] != ' ' && headers[end+2] != '\t' {
				break
			}
			end += 2
		}
		header := headers[:end]
		if len(header) > len(name) && header[len(name)] == ':' && strings.EqualFold(string(header[:len(name)]), name) {
			content := strings.ReplaceAll(string(header[len(name)+1:]), "\r\n", "")
			return overviewField.Replace(strings.TrimPrefix(content, " "))
		}
		headers = headers[min(end+2, len(headers)):]
	}
	return ""
}

// readerOverview answers OVER (RFC 3977 §8.3) and XOVER (RFC 2980 §2.8).
// They differ only in the reply to a range with no articles: OVER gives
// 423, XOVER 420, as XHDR does.
func (s *nntpSession) readerOverview(ctx context.Context, view *reader.View, command, args string) error {
	args = strings.Trim(args, " \t")
	var numbers readerRange
	if args != "" {
		if nntpwire.ValidMessageID(args) {
			return s.reply(503, "Overview by Message-ID unavailable")
		}
		var valid bool
		if numbers, valid = parseReaderRange(args); !valid {
			return s.reply(501, "Invalid article range")
		}
	}
	group, selected := view.Group(s.readerGroup)
	if !selected {
		return s.reply(412, "No newsgroup selected")
	}
	if args == "" {
		numbers = readerRange{s.readerArticle, s.readerArticle}
		if s.readerArticle == 0 {
			return s.reply(420, "Current article number is invalid")
		}
	} else {
		// Freeze the range at the current high-water mark so arrivals cannot
		// extend a running command.
		stats, err := group.Watermarks(ctx)
		if err != nil {
			return s.reply(403, "Group temporarily unavailable")
		}
		numbers.last = min(numbers.last, stats.High)
	}

	started := false
	output := bufio.NewWriter(s.conn)
	err := group.Walk(ctx, numbers.first, numbers.last, func(entry articles.GroupArticle) error {
		found, err := group.Read(ctx, entry)
		if errors.Is(err, reader.ErrNoArticle) {
			return nil // It has gone since the scan.
		}
		if err != nil {
			return err
		}
		raw := found.Raw
		if _, err := article.Parse(raw); err != nil {
			return err
		}
		if !started {
			started = true
			if err := s.reply(224, "Overview information follows"); err != nil {
				return err
			}
		}
		headers, body, _ := bytes.Cut(raw, []byte("\r\n\r\n"))
		_, err = fmt.Fprintf(output, "%d\t%s\t%s\t%s\t%s\t%s\t%d\t%d\r\n",
			entry.Number, headerContents(headers, "Subject"), headerContents(headers, "From"), headerContents(headers, "Date"),
			entry.MessageID, headerContents(headers, "References"), len(raw), bytes.Count(body, []byte("\r\n")))
		return err
	})
	switch {
	case started && err != nil:
		return err
	case started:
		return finishReaderBlock(output)
	case err != nil:
		return s.reply(403, "Overview temporarily unavailable")
	case args == "":
		return s.reply(420, "Current article number is invalid")
	case command == "XOVER":
		return s.reply(420, "No articles in that range")
	default:
		return s.reply(423, "No articles in that range")
	}
}
