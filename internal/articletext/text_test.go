package articletext_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"gonn/internal/articletext"
)

func TestText(t *testing.T) {
	t.Parallel()
	const multipart = "Content-Type: multipart/%; boundary=b\r\n\r\npreamble\r\n"
	for _, test := range []struct{ name, raw, want string }{
		{"plain", "Subject: x\r\n\r\nOne\r\n> two\r\n\r\n-- \r\nme", "One\n> two\n\n-- \nme\n"},
		{"empty", "Subject: x\r\n\r\n", ""},
		{"UTF-8 without a name", "Subject: x\r\n\r\nПривет\r\n", "Привет\n"},
		{"8-bit without a name", "Subject: x\r\n\r\nGr\xfc\xdfe\r\n", "Grüße\n"},
		{"character set", "Content-Type: text/plain; charset=koi8-r\r\n\r\n\xf0\xd2\xc9\xd7\xc5\xd4\r\n", "Привет\n"},
		{"base64", "Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n4Liq4Lin4Lix4Liq4LiU4Li1\r\n", "สวัสดี\n"},
		{"quoted-printable", "Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\nGr=C3=BC=\r\n=C3=9Fe\r\n", "Grüße\n"},
		{"HTML", "Content-Type: text/html\r\n\r\n<p>Buy <a href=\"https://shop.example/\">now</a><blockquote>said</blockquote>", "Buy now <https://shop.example/>\n> said\n"},
		{"alternative", strings.Replace(multipart, "%", "alternative", 1) + "--b\r\n\r\nplain\r\n--b\r\nContent-Type: text/html\r\n\r\n<b>rich</b>\r\n--b--\r\n", "plain\n"},
		{"attachment", strings.Replace(multipart, "%", "mixed", 1) + "--b\r\n\r\none\r\n--b\r\nContent-Type: image/png\r\n\r\nPNG\r\n--b\r\n\r\ntwo\r\n--b--\r\n", "one\ntwo\n"},
		{"article inside", "Content-Type: message/rfc822\r\n\r\nSubject: inner\r\n\r\nforwarded\r\n", "forwarded\n"},
		{"control characters", "Subject: x\r\n\r\na\x00b\x1bc\td\r\n", "abc\td\n"},
	} {
		if got := articletext.Text([]byte(test.raw), 1000); got != test.want {
			t.Errorf("%s: %q; want %q", test.name, got, test.want)
		}
	}
}

// The limit holds for what is read and for what comes out, and cuts no character.
func TestTextIsLimited(t *testing.T) {
	t.Parallel()
	const limit = 1001
	for name, raw := range map[string]string{
		"UTF-8":              "Subject: x\r\n\r\n" + strings.Repeat("ü", limit),
		"growing":            "Content-Type: text/plain; charset=windows-1251\r\n\r\n" + strings.Repeat("\xe0", limit),
		"many parts":         "Content-Type: multipart/mixed; boundary=b\r\n\r\n" + strings.Repeat("--b\r\n\r\na\r\n", limit),
		"quotations in HTML": "Content-Type: text/html\r\n\r\n<blockquote>" + strings.Repeat("a<br>", limit),
	} {
		got := articletext.Text([]byte(raw), limit)
		if len(got) == 0 || len(got) > limit || !utf8.ValidString(got) || strings.ContainsAny(got, "Ã�") {
			t.Errorf("%s: %d bytes: %.40q", name, len(got), got)
		}
	}
}

func BenchmarkText(b *testing.B) {
	line := "An ordinary line of text, as people write them in a newsgroup.\r\n"
	raw := []byte("Path: a.example!not-for-mail\r\nFrom: a@example.net\r\nSubject: x\r\nContent-Type: text/plain; charset=UTF-8\r\n" +
		"Content-Transfer-Encoding: 8bit\r\nMessage-ID: <1@example.net>\r\n\r\n" + strings.Repeat(line, 32))
	b.ReportAllocs()
	b.SetBytes(int64(len(raw)))
	for b.Loop() {
		articletext.Text(raw, 1<<18)
	}
}

// What a terminal would obey goes, the lines and their beginnings stay.
func TestSafeText(t *testing.T) {
	const text = "one\x1b[31m\r\n  two\u202e\tthree\u0085\n\n\xff\u009bfour\x00"
	if got, want := articletext.SafeText(text), "one[31m \n  two three \n\n\uFFFDfour"; got != want {
		t.Errorf("%q; want %q", got, want)
	}
}
