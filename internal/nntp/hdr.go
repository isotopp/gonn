package nntp

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/textproto"
	"slices"
	"strconv"
	"strings"

	"gonn/internal/article"
	"gonn/internal/metadata"
	"gonn/internal/nntpwire"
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
func (s *nntpSession) readerHeaders(ctx context.Context, view readerView, command, args string) error {
	xhdr := command == "XHDR"
	field, rest := nntpwire.SplitToken(strings.Trim(args, " \t"))
	rest = strings.Trim(rest, " \t")
	if !validHeaderField(field) {
		return s.reply(501, "Expected a field name")
	}
	if strings.HasPrefix(field, ":") && !strings.EqualFold(field, ":bytes") && !strings.EqualFold(field, ":lines") {
		return s.reply(503, command+" not permitted on "+field)
	}
	code := 225
	if xhdr {
		code = 221
	}
	if article.ValidMessageID(rest) {
		return s.headerByMessageID(ctx, view, code, field, rest, xhdr)
	}

	var numbers readerRange
	if rest != "" {
		var valid bool
		if numbers, valid = parseReaderRange(rest); !valid {
			return s.reply(501, "Invalid article range")
		}
	}
	if s.readerGroup == "" {
		return s.reply(412, "No newsgroup selected")
	}
	if rest == "" {
		numbers = readerRange{s.readerArticle, s.readerArticle}
		if s.readerArticle == 0 {
			return s.reply(420, "Current article number is invalid")
		}
	} else {
		// As OVER: arrivals cannot extend a running command.
		stats, err := s.service.history.GroupWatermarks(ctx, s.readerGroup)
		if err != nil {
			return s.reply(403, "Group temporarily unavailable")
		}
		numbers.last = min(numbers.last, stats.High)
	}

	started := false
	output := bufio.NewWriter(s.conn)
	err := s.walkReaderNumbers(ctx, numbers, func(entry metadata.GroupArticle) error {
		raw, memberships, err := s.readGroupArticle(ctx, entry)
		if err != nil || raw == nil {
			return err
		}
		if !started {
			started = true
			if err := s.reply(code, "Headers follow"); err != nil {
				return err
			}
		}
		return writeHeaderLine(output, strconv.FormatInt(entry.Number, 10), field, raw, view, memberships, xhdr)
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

// headerByMessageID answers the Message-ID form, over the groups of the
// view. HDR numbers the line 0; XHDR starts it with the Message-ID.
func (s *nntpSession) headerByMessageID(ctx context.Context, view readerView, code int, field, id string, xhdr bool) error {
	indexed, err := s.service.history.IndexedArticle(ctx, id)
	if err != nil {
		return s.reply(403, "Article temporarily unavailable")
	}
	if !slices.ContainsFunc(indexed.Memberships, func(m metadata.GroupMembership) bool { return view.visible(m.Group) }) {
		return s.reply(430, "No article with that Message-ID")
	}
	raw, err := s.service.storage.ReadArticle(indexed.Token)
	if err != nil {
		return s.reply(403, "Article temporarily unavailable")
	}
	if raw == nil {
		return s.reply(430, "No article with that Message-ID")
	}
	if err := s.reply(code, "Headers follow"); err != nil {
		return err
	}
	start := "0"
	if xhdr {
		start = id
	}
	output := bufio.NewWriter(s.conn)
	if err := writeHeaderLine(output, start, field, raw, view, indexed.Memberships, xhdr); err != nil {
		return err
	}
	return finishReaderBlock(output)
}

// writeHeaderLine writes one line: start, a space, and the field's
// contents. XHDR writes no line for a missing or empty header.
func writeHeaderLine(output *bufio.Writer, start, field string, raw []byte, view readerView, memberships []metadata.GroupMembership, xhdr bool) error {
	contents := fieldContents(raw, field, view, memberships)
	if xhdr && contents == "" {
		return nil
	}
	_, err := fmt.Fprintf(output, "%s %s\r\n", start, contents)
	return err
}

// fieldContents is a field of an article as RFC 3977 §8.5.2 gives it: a
// metadata item computed as OVER computes it, or the first occurrence of
// a header, unfolded, with each TAB made a space. Xref names the groups of
// the view, as HEAD gives it.
func fieldContents(raw []byte, field string, view readerView, memberships []metadata.GroupMembership) string {
	headers, body, _ := bytes.Cut(raw, []byte("\r\n\r\n"))
	switch {
	case strings.EqualFold(field, ":bytes"):
		return strconv.Itoa(len(raw))
	case strings.EqualFold(field, ":lines"):
		return strconv.Itoa(bytes.Count(body, []byte("\r\n")))
	}
	visible := slices.DeleteFunc(slices.Clone(memberships), func(m metadata.GroupMembership) bool {
		return !view.visible(m.Group)
	})
	block := readerArticleHeaders(headers, view.pathIdentity, visible)
	// Stored headers parsed when the article was filed, so an error here
	// leaves what was read before it.
	parsed, _ := textproto.NewReader(bufio.NewReader(bytes.NewReader(append(block, "\r\n"...)))).ReadMIMEHeader()
	return overviewField.Replace(parsed.Get(field))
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

// listHeaders answers LIST HEADERS of RFC 3977 §8.6. Every form of HDR
// takes the same fields, so the argument changes nothing.
func (s *nntpSession) listHeaders(_ context.Context, _ readerView, args string) error {
	if args != "" && !strings.EqualFold(args, "MSGID") && !strings.EqualFold(args, "RANGE") {
		return s.reply(501, "Expected MSGID or RANGE")
	}
	if err := s.reply(215, "Fields follow"); err != nil {
		return err
	}
	_, err := io.WriteString(s.conn, headerItems+".\r\n")
	return err
}
