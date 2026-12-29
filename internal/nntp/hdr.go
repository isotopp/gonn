package nntp

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"gonn/internal/articles"
	"gonn/internal/nntpwire"
	"gonn/internal/reader"
)

// HDR (RFC 3977 §8.5) and XHDR (RFC 2980 §2.6) give one field of an
// article, or of each article in a range. Any header can be asked for, so
// each article is read, as OVER reads it; the overview fields come out as
// OVER gives them. The metadata items are :bytes and :lines.

// headerItems is the LIST HEADERS block: any header, and the metadata
// items, for every form of HDR.
const headerItems = ":\r\n:bytes\r\n:lines\r\n"

// readerHeaders answers HDR and XHDR. They differ in the reply code, the
// start of a line by Message-ID, a missing header, and an empty range.
func (s *nntpSession) readerHeaders(ctx context.Context, view *reader.View, command, args string) error {
	xhdr := command == "XHDR"
	field, rest := nntpwire.SplitToken(strings.Trim(args, " \t"))
	rest = strings.Trim(rest, " \t")
	if !validHeaderField(field) {
		return s.reply(501, "Expected a field name")
	}
	if unknownMetadata(field) {
		return s.reply(503, command+" not permitted on "+field)
	}
	if nntpwire.ValidMessageID(rest) {
		return s.headerByMessageID(ctx, view, field, rest, xhdr)
	}

	var numbers readerRange
	if rest != "" {
		var valid bool
		if numbers, valid = parseReaderRange(rest); !valid {
			return s.reply(501, "Invalid article range")
		}
	}
	group, selected := view.Group(s.readerGroup)
	if !selected {
		return s.reply(412, "No newsgroup selected")
	}
	if rest == "" {
		numbers = readerRange{s.readerArticle, s.readerArticle}
		if s.readerArticle == 0 {
			return s.reply(420, "Current article number is invalid")
		}
	} else {
		// As OVER: arrivals cannot extend a running command.
		stats, err := group.Watermarks(ctx)
		if err != nil {
			return s.reply(403, "Group temporarily unavailable")
		}
		numbers.last = min(numbers.last, stats.High)
	}

	started := false
	output := s.block()
	err := group.Walk(ctx, numbers.first, numbers.last, func(entry articles.GroupArticle) error {
		found, err := group.Read(ctx, entry)
		if errors.Is(err, reader.ErrNoArticle) {
			return nil // It has gone since the scan.
		}
		if err != nil {
			return err
		}
		if !started {
			started = true
			if err := s.headersFollow(xhdr); err != nil {
				return err
			}
		}
		return writeHeaderLine(output, strconv.FormatInt(entry.Number, 10), field, found, xhdr)
	})
	switch {
	case started && err != nil:
		return err
	case started:
		return finishReaderBlock(output)
	case err != nil:
		return s.reply(403, "Headers temporarily unavailable")
	case rest == "":
		return s.reply(420, "Current article number is invalid")
	case xhdr:
		return s.reply(420, "No articles in that range")
	default:
		return s.reply(423, "No articles in that range")
	}
}

func (s *nntpSession) headersFollow(xhdr bool) error {
	if xhdr {
		return s.reply(221, "Headers follow")
	}
	return s.reply(225, "Headers follow")
}

// headerByMessageID answers the Message-ID form, over the groups of the
// view. HDR numbers the line 0; XHDR starts it with the Message-ID.
func (s *nntpSession) headerByMessageID(ctx context.Context, view *reader.View, field, id string, xhdr bool) error {
	found, err := view.Article(ctx, id)
	if errors.Is(err, reader.ErrNoArticle) {
		return s.reply(430, "No article with that Message-ID")
	}
	if err != nil {
		return s.reply(403, "Article temporarily unavailable")
	}
	if err := s.headersFollow(xhdr); err != nil {
		return err
	}
	start := "0"
	if xhdr {
		start = id
	}
	output := s.block()
	if err := writeHeaderLine(output, start, field, found, xhdr); err != nil {
		return err
	}
	return finishReaderBlock(output)
}

// writeHeaderLine writes one line: start, a space, and the field's
// contents. XHDR writes no line for a missing or empty header.
func writeHeaderLine(output *bufio.Writer, start, field string, found reader.Article, xhdr bool) error {
	contents := fieldContents(found, field)
	if xhdr && contents == "" {
		return nil
	}
	_, err := fmt.Fprintf(output, "%s %s\r\n", start, contents)
	return err
}

// fieldContents is a field of an article as RFC 3977 §8.5.2 gives it: a
// metadata item computed as OVER computes it, or the first occurrence of
// a header, as headerContents gives it. Xref names the groups of the
// view, as HEAD gives it.
func fieldContents(found reader.Article, field string) string {
	_, body, _ := bytes.Cut(found.Raw, []byte("\r\n\r\n"))
	switch {
	case strings.EqualFold(field, ":bytes"):
		return strconv.Itoa(len(found.Raw))
	case strings.EqualFold(field, ":lines"):
		return strconv.Itoa(bytes.Count(body, []byte("\r\n")))
	}
	return headerContents(found.Header(), field)
}

// validHeaderField reports whether field is a header name (printable
// ASCII without a colon) or a metadata item (a colon and such a name, or
// a lone colon, which no item matches).
func validHeaderField(field string) bool {
	name, _ := strings.CutPrefix(field, ":")
	if field == "" {
		return false
	}
	for i := range len(name) {
		if name[i] <= ' ' || name[i] > '~' || name[i] == ':' {
			return false
		}
	}
	return true
}

// unknownMetadata reports whether field is a metadata item that gonn does
// not have.
func unknownMetadata(field string) bool {
	return strings.HasPrefix(field, ":") && !strings.EqualFold(field, ":bytes") && !strings.EqualFold(field, ":lines")
}

// listHeaders answers LIST HEADERS of RFC 3977 §8.6. Every form of HDR
// takes the same fields, so the argument changes nothing.
func (s *nntpSession) listHeaders(_ context.Context, _ *reader.View, args string) error {
	if args != "" && !strings.EqualFold(args, "MSGID") && !strings.EqualFold(args, "RANGE") {
		return s.reply(501, "Expected MSGID or RANGE")
	}
	if err := s.reply(215, "Fields follow"); err != nil {
		return err
	}
	output := s.block()
	if _, err := output.WriteString(headerItems); err != nil {
		return err
	}
	return finishReaderBlock(output)
}
