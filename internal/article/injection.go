package article

import (
	"bytes"
	"crypto/rand"
	"errors"
	"net/mail"
	"strings"
	"time"
)

// InjectPost completes an ordinary reader proto-article according to RFC 5537
// Sections 3.2.1 and 3.5. Supplied Message-ID and Date fields remain intact.
func InjectPost(raw []byte, identity string, now time.Time) ([]byte, Parsed, error) {
	headers, end, err := readHeaders(raw)
	if err != nil {
		return nil, Parsed{}, err
	}
	for name := range headers {
		if strings.ContainsAny(name, " \t") {
			return nil, Parsed{}, errors.New("malformed article header name")
		}
	}
	for _, name := range []string{"Control", "Also-Control", "Supersedes"} {
		if len(headers.Values(name)) != 0 {
			return nil, Parsed{}, errors.New("reader posts must be ordinary articles")
		}
	}
	if len(headers.Values("Injection-Info")) != 0 || len(headers.Values("Xref")) != 0 {
		return nil, Parsed{}, errors.New("post contains an existing injection trace")
	}

	path, err := injectionPath(headers.Values("Path"), identity)
	if err != nil {
		return nil, Parsed{}, err
	}
	headers.Set("Path", path)
	headers.Set("Injection-Info", identity)
	added := [][2]string{{"Path", path}, {"Injection-Info", identity}}
	date := now.UTC().Format(time.RFC1123Z)
	hasID, hasDate := len(headers.Values("Message-ID")) != 0, len(headers.Values("Date")) != 0
	if !hasID {
		id := "<" + strings.ToLower(rand.Text()) + "@" + identity + ">"
		if !ValidMessageID(id) {
			return nil, Parsed{}, errors.New("site path-identity is too long for a generated Message-ID")
		}
		headers.Set("Message-ID", id)
		added = append(added, [2]string{"Message-ID", id})
	}
	if !hasDate {
		headers.Set("Date", date)
		added = append(added, [2]string{"Date", date})
	}
	// Posts that already include both fields may have been sent to other
	// injectors. Preserve any supplied Injection-Date and leave it absent
	// when both Date and Message-ID were supplied without it.
	if len(headers.Values("Injection-Date")) == 0 && (!hasDate || !hasID) {
		headers.Set("Injection-Date", date)
		added = append(added, [2]string{"Injection-Date", date})
	}

	parsed, err := parseHeaders(headers)
	if err != nil {
		return nil, Parsed{}, err
	}
	composed, _ := mail.ParseDate(headers.Get("Date")) // parseHeaders has validated Date.
	latest := now.Add(24 * time.Hour)
	if parsed.PostedAt.After(latest) || composed.After(latest) {
		return nil, Parsed{}, errors.New("post date is too far in the future")
	}

	output := make([]byte, 0, len(raw)+256)
	skip := false
	for line := range bytes.SplitSeq(raw[:end], []byte("\r\n")) {
		if len(line) > 0 && line[0] != ' ' && line[0] != '\t' {
			name, _, _ := bytes.Cut(line, []byte(":"))
			skip = bytes.EqualFold(name, []byte("Path"))
		}
		if !skip {
			output = append(output, line...)
			output = append(output, "\r\n"...)
		}
	}
	for _, field := range added {
		output = append(output, field[0]...)
		output = append(output, ": "...)
		output = append(output, field[1]...)
		output = append(output, "\r\n"...)
	}
	return append(output, raw[end+2:]...), parsed, nil
}

func injectionPath(values []string, identity string) (string, error) {
	if len(values) == 0 {
		return identity + "!.POSTED!not-for-mail", nil
	}
	if len(values) != 1 {
		return "", errors.New("expected at most one Path header")
	}
	for component := range strings.SplitSeq(values[0], "!") {
		component = strings.ToUpper(strings.TrimSpace(component))
		if component == ".POSTED" || strings.HasPrefix(component, ".POSTED.") {
			return "", errors.New("post contains an existing injection trace")
		}
	}
	if _, err := parsePath(values[0]); err != nil {
		return "", err
	}
	return identity + "!.POSTED!" + values[0], nil
}
