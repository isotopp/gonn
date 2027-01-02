package admission

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net/textproto"
	"slices"
	"strings"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/controlkeys"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/pgpcontrol"
)

const (
	checkgroupsType = "application/news-checkgroups"
	// maxBoundaries is how many boundaries of a body are tried. Parts in parts have
	// two or three.
	maxBoundaries = 5
)

// readHiddenList looks in the body of a signed checkgroups for a list that
// Content-Type and Content-Transfer-Encoding do not announce. The signature covers
// the body, but often not those two. So they can be lost or replaced on the way, and
// then the body is read as plain text, with other groups or another moderation than
// its author wrote.
//
// The body shows itself how it is meant: by the lines between its parts, or by
// the characters of its encoding. If that gives another list than shown, the
// result is that list, with the doubt for the review list. If the body has parts
// without a list that can be read, there is only the doubt, and if all is well,
// neither. Another description is no difference: a plain one can look like an encoded one. A header
// that is signed is as its author wrote it, and is not guessed at.
func (a *Service) readHiddenList(parsed article.Parsed, raw []byte, shown metadata.PendingControl) (metadata.PendingControl, controlkeys.Names, error) {
	none, noNames := metadata.PendingControl{}, controlkeys.Names{}
	// Blanks at the end of a line do not count for the signature, so anyone can add them.
	body := trimLineEnds(articleBody(raw))
	silent := slog.New(slog.DiscardHandler)

	if !pgpcontrol.Signs(raw, "Content-Type") {
		if boundaries := partBoundaries(body); len(boundaries) > 0 {
			const leavesOut = "the signature leaves out Content-Type, and "
			if len(boundaries) > maxBoundaries {
				return none, noNames, errors.New(leavesOut + "the body has parts with too many different boundaries")
			}
			same := false
			for _, boundary := range boundaries {
				headers := textproto.MIMEHeader{"Content-Type": {mime.FormatMediaType("multipart/mixed", map[string]string{"boundary": boundary})}}
				content, isEntity, err := article.Entity(headers, body, checkgroupsType)
				if err != nil || !isEntity {
					continue
				}
				list, names, readable := a.readGroupList(silent, parsed, content)
				if !readable {
					return none, noNames, errors.New(leavesOut + "gonn cannot read the list in the parts of the body")
				}
				if !sameGroups(list, shown) {
					return list, names, errors.New(leavesOut + "the list in the parts of the body is another one than the body read as a whole; the one in the parts is shown")
				}
				same = true
			}
			if !same {
				return none, noNames, errors.New(leavesOut + "the body has parts, but gonn finds no list in them")
			}
			return none, noNames, nil
		}
	} else if kind, _, _ := strings.Cut(parsed.Headers.Get("Content-Type"), ";"); strings.EqualFold(strings.TrimSpace(kind), "multipart/mixed") {
		return none, noNames, nil // Each part says how it is encoded, and is signed.
	}

	// Base64 first: it can end in "=", as a line in quoted-printable does.
	encodings, why := []string{"base64", "quoted-printable"}, "the signature leaves out Content-Transfer-Encoding, and "
	if pgpcontrol.Signs(raw, "Content-Transfer-Encoding") {
		// Plain text is read as it is, whatever encoding it names.
		encodings, why = []string{strings.ToLower(strings.TrimSpace(parsed.Headers.Get("Content-Transfer-Encoding")))}, "Content-Type does not say that the body is a list, and "
	}
	for _, encoding := range encodings {
		var content []byte
		switch encoding {
		case "quoted-printable":
			content = decodeQuotedLines(body)
		case "base64":
			decoded, isEntity, err := article.Entity(textproto.MIMEHeader{"Content-Type": {checkgroupsType}, "Content-Transfer-Encoding": {encoding}}, body, checkgroupsType)
			if err != nil || !isEntity {
				continue
			}
			content = decoded
		default:
			continue
		}
		if bytes.Equal(content, body) {
			continue
		}
		list, names, readable := a.readGroupList(silent, parsed, content)
		// A few short names can look like base64, but what comes out is no list.
		if !readable || len(list.Checkgroups.Groups) == 0 || sameGroups(list, shown) {
			continue
		}
		return list, names, fmt.Errorf("%sread as %s it is another list; that one is shown", why, encoding)
	}
	return none, noNames, nil
}

// sameGroups reports whether two readings of a checkgroups have the same scope and the
// same groups with the same moderation.
func sameGroups(a, b metadata.PendingControl) bool {
	return a.Checkgroups != nil && b.Checkgroups != nil && a.Scope == b.Scope &&
		slices.EqualFunc(a.Checkgroups.Groups, b.Checkgroups.Groups, func(a, b groups.Group) bool {
			return a.Name == b.Name && a.Moderated == b.Moderated
		})
}

// trimLineEnds removes the blanks at the end of each line.
func trimLineEnds(body []byte) []byte {
	trimmed := make([]byte, 0, len(body))
	for line := range bytes.Lines(body) {
		content := bytes.TrimRight(line, " \t\r\n")
		trimmed = append(append(trimmed, content...), "\r\n"...)
	}
	return trimmed
}

// partBoundaries returns the boundaries of the parts that a body shows, up to one more
// than maxBoundaries. A boundary is in a line with "--" before it. After that
// comes the header of a part with a field that begins with "Content-", or later a line
// that has "--" after the boundary too. A ruler of dashes is none.
func partBoundaries(body []byte) []string {
	var boundaries []string
	add := func(boundary string) {
		if len(boundaries) <= maxBoundaries && !slices.Contains(boundaries, boundary) {
			boundaries = append(boundaries, boundary)
		}
	}
	seen := map[string]bool{}
	open := "" // The boundary above the header that the line is in.
	for line := range strings.Lines(string(body)) {
		line = strings.TrimRight(line, " \t\r\n")
		if boundary, found := strings.CutPrefix(line, "--"); found {
			if closed, ends := strings.CutSuffix(boundary, "--"); ends && seen[closed] && strings.Trim(closed, "-") != "" {
				add(closed)
			}
			seen[boundary], open = true, boundary
			continue
		}
		if open == "" {
			continue
		}
		name, _, isField := strings.Cut(line, ":")
		switch {
		case isField && len(name) >= len("Content-") && strings.EqualFold(name[:len("Content-")], "Content-"):
			add(open)
			open = ""
		case line == "" || line[0] != ' ' && line[0] != '\t' && (!isField || strings.ContainsAny(name, " \t")):
			open = ""
		}
	}
	return boundaries
}

// decodeQuotedLines reads a body whose lines have no blanks at the end as
// quoted-printable. What cannot be an encoded character stays as it is, and so do
// lines that end in more than one "=" or have nothing else: plain text has such
// lines, but no encoder writes them.
func decodeQuotedLines(body []byte) []byte {
	decoded := make([]byte, 0, len(body))
	for line := range bytes.Lines(body) {
		content := bytes.TrimRight(line, "\r\n")
		before, joined := bytes.CutSuffix(content, []byte("="))
		joined = joined && !bytes.HasSuffix(before, []byte("=")) && len(bytes.Trim(before, "= \t")) > 0
		if joined {
			content = before
		}
		for i := 0; i < len(content); i++ {
			if content[i] == '=' && i+2 < len(content) {
				high, isHigh := hexDigit(content[i+1])
				low, isLow := hexDigit(content[i+2])
				if isHigh && isLow {
					decoded = append(decoded, high<<4|low)
					i += 2
					continue
				}
			}
			decoded = append(decoded, content[i])
		}
		if !joined {
			decoded = append(decoded, "\r\n"...)
		}
	}
	return decoded
}

func hexDigit(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	}
	return 0, false
}
