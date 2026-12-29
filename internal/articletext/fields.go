package articletext

import (
	"bytes"
	"net/mail"
	"slices"
	"strings"
	"time"
)

// Fields returns the unfolded values of the header fields with these names,
// which are in lower case. Of a repeated field the first one counts. It is much
// faster than Decode, which reads the whole article.
func Fields(header []byte, names ...string) map[string][]byte {
	longest := 0
	for _, name := range names {
		longest = max(longest, len(name))
	}
	fields := make(map[string][]byte, len(names))
	current := ""
	for line := range bytes.SplitSeq(header, []byte("\r\n")) {
		if len(line) > 0 && (line[0] == ' ' || line[0] == '\t') {
			if current != "" {
				fields[current] = append(fields[current], line...)
			}
			continue
		}
		current = ""
		name, value, _ := bytes.Cut(line, []byte(":"))
		if len(name) > longest {
			continue
		}
		lower := strings.ToLower(string(name))
		if _, repeated := fields[lower]; !repeated && slices.Contains(names, lower) {
			current = lower
			// A copy, since a continuation would be written behind it.
			fields[lower] = bytes.Clone(value)
		}
	}
	return fields
}

// DecodeField decodes an unfolded value, as Fields returns it, like Decode does
// for an article. Each value goes alone, so that one that is too long does not
// keep out the next.
func DecodeField(name string, value []byte) string {
	decoded := Decode(append([]byte(name+": "), value...), "")
	if len(decoded.Headers) == 0 {
		return ""
	}
	return decoded.Headers[0].Value
}

// SentDate returns when an article was sent. gonn files none without a valid
// Date, or with one from the future, unless it has an Injection-Date: then
// only that was compared with the clock. So that one stands in for a Date
// more than a day later, as well as for one before 1970. It is close to the
// time of arrival, and it is in the article, so no other lookup is needed.
func SentDate(date, injectionDate string) time.Time {
	// The space after the colon has to go: with it, ParseDate takes no zone
	// in letters, such as GMT.
	sent, err := mail.ParseDate(strings.TrimSpace(date))
	usable := err == nil && sent.Unix() >= 0
	injected, err := mail.ParseDate(strings.TrimSpace(injectionDate))
	if err == nil && (!usable || sent.After(injected.Add(24*time.Hour))) {
		sent, usable = injected, injected.Unix() >= 0
	}
	// The JSON interfaces have no years beyond 9999.
	if sent = sent.UTC(); !usable || sent.Year() > 9999 {
		return time.Unix(0, 0).UTC()
	}
	return sent
}

// SplitAuthor returns the name and the address of the first author in a From
// field. Each is empty if it is missing. The name is to be taken from the decoded
// field, and the address from the raw one: there an encoded name cannot pass for
// an address.
func SplitAuthor(from string) (shown, mailbox string) {
	var name, address, comment strings.Builder
	var quoted, escaped, inAddress, hasAddress bool
	comments := 0
	out := func() *strings.Builder {
		switch {
		case comments > 0:
			return &comment
		case inAddress:
			return &address
		}
		return &name
	}
scan:
	for _, r := range from {
		switch {
		case escaped:
			escaped = false
			out().WriteRune(r)
		case r == '\\' && (quoted || comments > 0):
			escaped = true
		case r == '"' && comments == 0:
			quoted = !quoted
		case quoted:
			out().WriteRune(r)
		case r == '(':
			if comments++; comments > 1 {
				comment.WriteRune(r)
			}
		case r == ')' && comments > 0:
			if comments--; comments > 0 {
				comment.WriteRune(r)
			}
		case comments > 0:
			comment.WriteRune(r)
		case r == '<':
			inAddress, hasAddress = true, true
		case r == '>':
			inAddress = false
		case r == ',':
			break scan
		default:
			out().WriteRune(r)
		}
	}
	shown, mailbox = strings.TrimSpace(name.String()), strings.TrimSpace(address.String())
	if !hasAddress {
		// What stands outside of the comments is the address.
		shown, mailbox = "", shown
	}
	if shown == "" {
		shown = strings.TrimSpace(comment.String())
	}
	return shown, mailbox
}
