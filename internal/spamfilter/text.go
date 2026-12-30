package spamfilter

import "gonn/internal/articletext"

// maxText is how much of a body is read as text, in bytes.
const maxText = 256 << 10

// text returns the text of the body as a reader sees it, without attachments:
// decoded, as UTF-8, with a line feed after each line. Quoted lines are in it and
// begin with ">". It is worked out once for each article.
func (s *subject) text() string {
	if !s.decoded {
		s.bodyText, s.decoded = articletext.Text(s.Raw, maxText), true
	}
	return s.bodyText
}
