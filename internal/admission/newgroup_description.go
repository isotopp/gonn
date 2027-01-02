package admission

import (
	"errors"
	"log/slog"
	"strings"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/logtext"
)

// newsgroupsTag is the line before a newsgroups line in a newgroup body
// (RFC 5537 §4.2 newsgroups-tag).
const newsgroupsTag = "For your newsgroups file:"

// newgroupDescription returns the description a newgroup's body gives
// its group, or "" without a usable one (RFC 5537 §5.2.1). The newsgroups
// line comes from the application/news-groupinfo entity, the whole body
// or a part of multipart/mixed, after the optional tag; without such an
// entity, from the line after the tag anywhere in the body. The
// description is used only when the line names the Control header's
// group, its " (Moderated)" flag agrees with the header, and it passes
// the character rules. A description found but not used is written to log;
// the newgroup itself is handled as without one.
func newgroupDescription(log *slog.Logger, parsed article.Parsed, body []byte, message groupControl) string {
	var line string
	var found bool
	entity, isEntity, err := article.Entity(parsed.Headers, body, "application/news-groupinfo")
	switch {
	case isEntity:
		line, found = groupinfoLine(string(entity))
		if !found {
			return dropDescription(log, message, "the application/news-groupinfo entity holds no newsgroups line")
		}
	case err != nil && !errors.Is(err, article.ErrNoEntity):
		log.Info("newgroup MIME body not read", "message-id", message.MessageID, "group", logtext.Value(message.Group), "error", logtext.Error(err))
		fallthrough
	default:
		if line, found = taggedLine(string(body)); !found {
			return ""
		}
	}
	name, description, moderated := groups.ParseNewsgroupsLine(line)
	switch {
	case name != message.Group:
		return dropDescription(log, message, "the newsgroups line names "+logtext.Value(name))
	case moderated != message.Moderated:
		return dropDescription(log, message, "the newsgroups line's (Moderated) flag disagrees with the Control header")
	}
	if err := groups.CheckDescription(description); err != nil {
		return dropDescription(log, message, err.Error())
	}
	return description
}

func dropDescription(log *slog.Logger, message groupControl, reason string) string {
	log.Info("newgroup description not used", "message-id", message.MessageID, "group", logtext.Value(message.Group), "reason", reason)
	return ""
}

// groupinfoLine returns the newsgroups line of an
// application/news-groupinfo body: its first line that is not blank, or
// the line after it when that is the tag.
func groupinfoLine(body string) (string, bool) {
	lines := bodyLines(body)
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	if len(lines) > 0 && strings.TrimRight(lines[0], " \t") == newsgroupsTag {
		lines = lines[1:]
	}
	if len(lines) == 0 || strings.TrimSpace(lines[0]) == "" {
		return "", false
	}
	return lines[0], true
}

// taggedLine returns the line after the first tag line of a body, the
// convention before application/news-groupinfo (RFC 5537 §5.2.1).
func taggedLine(body string) (string, bool) {
	lines := bodyLines(body)
	for i, line := range lines {
		if strings.TrimRight(line, " \t") == newsgroupsTag {
			if i+1 < len(lines) && strings.TrimSpace(lines[i+1]) != "" {
				return lines[i+1], true
			}
			return "", false
		}
	}
	return "", false
}

// bodyLines splits a body into lines without their CRLF or LF ends.
func bodyLines(body string) []string {
	return strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
}
