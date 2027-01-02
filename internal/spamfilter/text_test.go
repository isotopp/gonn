package spamfilter

import (
	"bytes"
	"testing"

	"github.com/isotopp/gonn/internal/article"
)

func TestTextIsDecodedOnce(t *testing.T) {
	s := subject{Article: posted(t, "local.test", "Hello\r\n> quoted\r\n")}
	for range 2 {
		if got, others := s.text(); string(got) != "Hello\n> quoted\n" || others != len(got) {
			t.Errorf("%q, others from %d", got, others)
		}
		s.Raw = nil
	}
}

// Reading a plain body as it came gives the same key as decoding it.
func FuzzPlainBody(f *testing.F) {
	for _, contentType := range []string{"", "text/plain", "text/plain; charset=UTF-8; format=flowed", "text/plain; charset=us-ascii", "text/plain; charset*=''koi8-r", "text/html"} {
		f.Add(contentType, "8bit", []byte("Hello Wörld\r\n> quoted\r\n \t>> too\r\nПривет ΟΔΟΣ 42 !\x00a\r\n\r\nend"))
		f.Add(contentType, "", []byte("Gr\xfc\xdfe\r\n\xef\xbb\xbfx\xd0"))
	}
	f.Fuzz(func(t *testing.T, contentType, encoding string, body []byte) {
		header := "Path: a.example!x\r\nFrom: a@example.net\r\nNewsgroups: local.test\r\nSubject: x\r\nMessage-ID: <1@example.net>\r\nDate: Tue, 29 Dec 2026 12:00:00 +0000\r\n"
		if contentType != "" {
			header += "Content-Type: " + contentType + "\r\n"
		}
		if encoding != "" {
			header += "Content-Transfer-Encoding: " + encoding + "\r\n"
		}
		raw := append([]byte(header+"\r\n"), body...)
		parsed, err := article.Parse(raw)
		if err != nil || bytes.Contains(bytes.ReplaceAll(body, []byte("\r\n"), nil), []byte("\r")) {
			return // NNTP takes no bare CR.
		}
		s := subject{Article: Article{Parsed: parsed, Raw: raw}}
		plain := s.rawBody()
		if len(plain) > maxCompared || !s.isPlain(plain) {
			return
		}
		var a, b keyBuffer
		texts, _ := s.text()
		if a.addLetters(plain, false) != b.addLetters(texts, false) || !bytes.Equal(a.content, b.content) {
			t.Errorf("%q as it came, %q decoded", a.content, b.content)
		}
	})
}
