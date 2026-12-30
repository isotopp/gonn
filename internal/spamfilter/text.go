package spamfilter

import (
	"bytes"
	"strings"
	"unicode/utf8"

	"gonn/internal/articletext"
)

// maxText is how much of a body is read as text, in bytes.
const maxText = 256 << 10

// text returns the text of the body as a reader sees it, without attachments:
// decoded, as UTF-8, with a line feed after each line. Quoted lines are in it and
// begin with ">". It is worked out once for each article.
func (s *subject) text() string {
	if !s.decoded {
		s.decodedBody, s.decoded = articletext.Text(s.Raw, maxText), true
	}
	return s.decodedBody
}

// plainBody returns the body as it came, as much of it as text reads, if there is
// nothing to decode in it, which is so for most articles. Then text differs from
// it in the line ends and in control characters alone.
func (s *subject) plainBody() (body []byte, plain bool) {
	headers := s.Parsed.Headers
	switch strings.ToLower(headers.Get("Content-Transfer-Encoding")) {
	case "", "7bit", "8bit":
	default:
		return nil, false
	}
	if len(headers.Values("Content-Disposition")) != 0 {
		return nil, false
	}
	named := false // The article says that it is UTF-8.
	if contentType := headers.Get("Content-Type"); contentType != "" {
		mediaType, parameter := articletext.Parameters([]byte(contentType))
		if mediaType != "text/plain" {
			return nil, false
		}
		switch strings.ToLower(parameter("charset")) {
		case "utf-8":
			named = true
		case "us-ascii":
		case "":
			if strings.Contains(contentType, "*") { // Perhaps in the form of RFC 2231.
				return nil, false
			}
		default:
			return nil, false
		}
	}
	_, body, _ = bytes.Cut(s.Raw, []byte("\r\n\r\n"))
	if len(body) > maxText {
		// text cuts it at a whole character.
		return nil, false
	}
	return body, named || utf8.Valid(body)
}
