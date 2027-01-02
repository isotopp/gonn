package spamfilter

import (
	"bytes"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/articletext"
	"github.com/isotopp/gonn/internal/spamrules"
)

// maxText is how much of a body is read as text, in bytes. The rules search no more.
const maxText = spamrules.MaxText

// maxCompared is how much of a body the check body compares, in bytes. The length
// of a longer one is a part of its key, so two long texts with the same beginning
// are the same only if they are equally long.
const maxCompared = 8 << 10

// text returns the texts of the body, without attachments: decoded, as UTF-8, with
// a line feed after each line. Quoted lines are in it and begin with ">". First comes
// what a reader sees. From others on it has what is only in another form of the text,
// such as HTML behind a plain text. It is worked out once for each article.
func (s *subject) text() (texts []byte, others int) {
	if !s.decoded {
		s.texts, s.otherTexts = articletext.AppendTexts(s.texts[:0], s.Raw, maxText)
		s.decoded = true
	}
	return s.texts, s.otherTexts
}

// rawBody returns the body as it came.
func (s *subject) rawBody() []byte {
	_, body, _ := bytes.Cut(s.Raw, []byte("\r\n\r\n"))
	return body
}

// compared returns the text for the check body, as text does: that of the first
// maxCompared bytes of the body. If there is nothing to decode, as in most articles,
// it is the body as it came, which differs from the text in the line ends and in
// control characters alone. It is without yEnc and uuencode, but base64 may be in it.
func (s *subject) compared() (texts []byte, others int) {
	raw, body := s.Raw, s.rawBody()
	header := len(raw) - len(body)
	binary := s.binary().hit
	if binary {
		body = aroundBinary(body, maxCompared)
		raw = append(slices.Clip(raw[:header]), body...)
	}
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
		return cut, len(cut)
	case len(cut) == len(body) && !binary:
		return s.text()
	}
	return articletext.AppendTexts(nil, raw[:header+len(cut)], maxCompared)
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
