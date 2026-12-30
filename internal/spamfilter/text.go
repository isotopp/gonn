package spamfilter

import (
	"bytes"
	"strings"
	"unicode/utf8"

	"gonn/internal/articletext"
)

// maxText is how much of a body is read as text, in bytes.
const maxText = 256 << 10

// maxCompared is how much of a body the check body compares, in bytes. The length
// of a longer one is a part of its key, so two long texts with the same beginning
// are the same only if they are equally long.
const maxCompared = 8 << 10

// text returns the text of the body as a reader sees it, without attachments:
// decoded, as UTF-8, with a line feed after each line. Quoted lines are in it and
// begin with ">". It is worked out once for each article.
func (s *subject) text() string {
	if !s.decoded {
		s.decodedBody, s.decoded = articletext.Text(s.Raw, maxText), true
	}
	return s.decodedBody
}

// rawBody returns the body as it came.
func (s *subject) rawBody() []byte {
	_, body, _ := bytes.Cut(s.Raw, []byte("\r\n\r\n"))
	return body
}

// compared returns the text for the check body: that of the first maxCompared
// bytes of the body. It is the same as text for a shorter body, but if there is
// nothing to decode, as in most articles, it is the body as it came, which differs
// from the text in the line ends and in control characters alone.
func (s *subject) compared() []byte {
	body := s.rawBody()
	header := len(s.Raw) - len(body)
	cut := body
	if len(body) > maxCompared {
		cut = body[:maxCompared]
		// The last character may be incomplete.
		for i := 1; i < utf8.UTFMax; i++ {
			if start := len(cut) - i; utf8.RuneStart(cut[start]) {
				if !utf8.FullRune(cut[start:]) {
					cut = cut[:start]
				}
				break
			}
		}
	}
	switch {
	case s.isPlain(cut):
		return cut
	case len(cut) == len(body):
		return []byte(s.text())
	}
	return []byte(articletext.Text(s.Raw[:header+len(cut)], maxCompared))
}

// isPlain reports whether there is nothing to decode in body, which is the body or
// its beginning.
func (s *subject) isPlain(body []byte) bool {
	headers := s.Parsed.Headers
	switch strings.ToLower(headers.Get("Content-Transfer-Encoding")) {
	case "", "7bit", "8bit":
	default:
		return false
	}
	if len(headers.Values("Content-Disposition")) != 0 {
		return false
	}
	if contentType := headers.Get("Content-Type"); contentType != "" {
		mediaType, parameter := articletext.Parameters([]byte(contentType))
		if mediaType != "text/plain" {
			return false
		}
		switch strings.ToLower(parameter("charset")) {
		case "utf-8":
			return true
		case "us-ascii":
		case "":
			if strings.Contains(contentType, "*") { // Perhaps in the form of RFC 2231.
				return false
			}
		default:
			return false
		}
	}
	return utf8.Valid(body)
}
