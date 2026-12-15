package nntp

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"

	"gonn/internal/article"
	"gonn/internal/metadata"
	"gonn/internal/nntpwire"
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
func (s *nntpSession) readerOverview(ctx context.Context, _ readerView, command, args string) error {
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
	if s.readerGroup == "" {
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
		stats, err := s.service.history.GroupWatermarks(ctx, s.readerGroup)
		if err != nil {
			return s.reply(403, "Group temporarily unavailable")
		}
		numbers.last = min(numbers.last, stats.High)
	}

	started := false
	output := bufio.NewWriter(s.conn)
	err := s.walkReaderNumbers(ctx, numbers, func(entry metadata.GroupArticle) error {
		raw, _, err := s.readGroupArticle(ctx, entry)
		if err != nil || raw == nil {
			return err
		}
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

// readGroupArticle reads the article of a range scan's entry in the
// current group, with its group memberships. It returns no article if the
// entry has gone since the scan.
func (s *nntpSession) readGroupArticle(ctx context.Context, entry metadata.GroupArticle) ([]byte, []metadata.GroupMembership, error) {
	indexed, err := s.service.history.IndexedArticle(ctx, entry.MessageID)
	if err != nil {
		return nil, nil, err
	}
	// A number found by the range scan may have expired by now. Check
	// that the body token still belongs to this exact numbered filing.
	membership := metadata.GroupMembership{Group: s.readerGroup, Number: entry.Number}
	if !slices.Contains(indexed.Memberships, membership) {
		return nil, nil, nil
	}
	raw, err := s.service.storage.ReadArticle(indexed.Token)
	return raw, indexed.Memberships, err
}
