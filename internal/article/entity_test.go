package article_test

import (
	"errors"
	"net/textproto"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/article"
)

func crlf(lines ...string) []byte {
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func mimeHeaders(pairs ...string) textproto.MIMEHeader {
	headers := textproto.MIMEHeader{}
	for i := 0; i+1 < len(pairs); i += 2 {
		headers.Add(pairs[i], pairs[i+1])
	}
	return headers
}

// RFC 5537 §5.2.1: the entity is the whole body or a part of a
// multipart/mixed body. Its transfer encoding is undone.
func TestEntity(t *testing.T) {
	const groupinfo = "application/news-groupinfo"
	multipart := crlf(
		"This is a MIME control message.",
		"--nxtprt",
		"Content-Type: text/plain; charset=us-ascii",
		"",
		"Some text.",
		"--nxtprt",
		"Content-Type: Application/News-GroupInfo; charset=us-ascii",
		"",
		"For your newsgroups file:",
		"example.admin.info\tAbout the example.* groups (Moderated)",
		"",
		"--nxtprt--",
	)
	for _, test := range []struct {
		name    string
		headers textproto.MIMEHeader
		body    []byte
		want    string
		found   bool
		err     error
	}{
		{"whole body", mimeHeaders("Content-Type", "application/news-groupinfo; charset=us-ascii"),
			crlf("For your newsgroups file:", "a.b\tA B"), "For your newsgroups file:\r\na.b\tA B\r\n", true, nil},
		{"whole body, 8bit", mimeHeaders("Content-Type", groupinfo, "Content-Transfer-Encoding", "8bit"),
			crlf("a.b\tCaf\xe9"), "a.b\tCaf\xe9\r\n", true, nil},
		{"whole body, quoted-printable", mimeHeaders("Content-Type", groupinfo,
			"Content-Transfer-Encoding", "Quoted-Printable"), crlf("a.b\tCaf=E9 =", "au lait"), "a.b\tCaf\xe9 au lait\r\n", true, nil},
		{"whole body, base64", mimeHeaders("Content-Type", groupinfo, "Content-Transfer-Encoding", "base64"),
			crlf("YS5iCUEgQg0K"), "a.b\tA B\r\n", true, nil},
		{"inside multipart/mixed", mimeHeaders("Content-Type", `multipart/mixed; boundary="nxtprt"`), multipart,
			"For your newsgroups file:\r\nexample.admin.info\tAbout the example.* groups (Moderated)\r\n", true, nil},
		{"part encoded base64", mimeHeaders("Content-Type", "multipart/mixed; boundary=b"), crlf(
			"--b", "Content-Type: application/news-groupinfo", "Content-Transfer-Encoding: base64", "",
			"YS5iCUEgQg0K", "--b--"), "a.b\tA B\r\n", true, nil},
		{"part encoded quoted-printable", mimeHeaders("Content-Type", "multipart/mixed; boundary=b"), crlf(
			"--b", "Content-Type: application/news-groupinfo", "Content-Transfer-Encoding: quoted-printable", "",
			"a.b\tCaf=E9", "--b--"), "a.b\tCaf\xe9", true, nil},
		{"multipart without it", mimeHeaders("Content-Type", "multipart/mixed; boundary=b"), crlf(
			"--b", "Content-Type: text/plain", "", "text", "--b--"), "", false, article.ErrNoEntity},
		{"no MIME headers", mimeHeaders(), crlf("For your newsgroups file:", "a.b\tA B"), "", false, nil},
		{"text/plain", mimeHeaders("Content-Type", "text/plain"), crlf("a.b\tA B"), "", false, nil},
		{"malformed parameter", mimeHeaders("Content-Type", groupinfo+"; charset", "Content-Transfer-Encoding", "base64"),
			[]byte("YS5iCUEgQg0K"), "a.b\tA B\r\n", true, nil},
		{"text/plain, malformed parameter", mimeHeaders("Content-Type", "text/plain; charset"), crlf("a.b\tA B"), "", false, nil},
		{"other multipart", mimeHeaders("Content-Type", "multipart/alternative; boundary=b"), crlf(
			"--b", "Content-Type: application/news-groupinfo", "", "a.b\tA B", "--b--"), "", false, nil},
	} {
		got, found, err := article.Entity(test.headers, test.body, groupinfo)
		if string(got) != test.want || found != test.found || !errors.Is(err, test.err) {
			t.Errorf("%s: Entity = %q, %v, %v; want %q, %v, %v", test.name, got, found, err, test.want, test.found, test.err)
		}
	}
}

// A malformed MIME structure or an unknown transfer encoding is an
// error, not an empty entity.
func TestEntityRefuses(t *testing.T) {
	const groupinfo = "application/news-groupinfo"
	for _, test := range []struct {
		name    string
		headers textproto.MIMEHeader
		body    []byte
	}{
		{"bad Content-Type", mimeHeaders("Content-Type", "multipart/mixed; boundary"), crlf("--b", "", "x", "--b--")},
		{"no boundary", mimeHeaders("Content-Type", "multipart/mixed"), crlf("--b", "", "x", "--b--")},
		{"unknown encoding", mimeHeaders("Content-Type", groupinfo, "Content-Transfer-Encoding", "x-uuencode"), crlf("x")},
		{"bad base64", mimeHeaders("Content-Type", groupinfo, "Content-Transfer-Encoding", "base64"), crlf("!!!")},
	} {
		if got, found, err := article.Entity(test.headers, test.body, groupinfo); err == nil || found || errors.Is(err, article.ErrNoEntity) {
			t.Errorf("%s: Entity = %q, %v, %v; want an error", test.name, got, found, err)
		}
	}
}
