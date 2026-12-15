package moderators

import (
	"crypto/rand"
	"encoding/base64"
	"mime"
	"net/textproto"
	"strings"
	"time"

	"gonn/internal/groups"
)

// Mail returns the mail that takes a post to the moderator of group, in the
// group's submission form. from and to have passed submission.CheckAddress;
// headers are those of the post.
func Mail(group groups.Group, from, to string, post []byte, headers textproto.MIMEHeader, now time.Time) []byte {
	if group.SubmissionForm() == groups.SubmissionPlain {
		return plainMail(to, post, headers)
	}
	return wrappedMail(group.Name, from, to, post, headers, now)
}

// plainMail is the post with a To field in front if it has none. RFC 5322
// requires no more than the post has, but mail without To is often taken
// for spam.
func plainMail(to string, post []byte, headers textproto.MIMEHeader) []byte {
	if len(headers.Values("To")) != 0 {
		return post
	}
	return append([]byte("To: "+to+"\r\n"), post...)
}

// base64Line is the length of a line of base64 (RFC 2045 section 6.8).
const base64Line = 76

// wrappedMail is a mail of the site with the post as its body. In base64,
// no mail server on the way can change a byte of the post. There is no
// Auto-Submitted field, since software that takes submissions may drop mail
// that has it.
func wrappedMail(group, from, to string, post []byte, headers textproto.MIMEHeader, now time.Time) []byte {
	_, domain, _ := strings.Cut(from, "@")
	var mail strings.Builder
	mail.WriteString("From: " + from + "\r\n" +
		"To: " + to + "\r\n" +
		"Subject: Post to " + group + ":" + subjectText(headers.Get("Subject")) + "\r\n" +
		"Date: " + now.UTC().Format(time.RFC1123Z) + "\r\n" +
		"Message-ID: <" + rand.Text() + "@" + domain + ">\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: application/news-transmission; usage=moderate\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n")
	for body := base64.StdEncoding.EncodeToString(post); body != ""; {
		line := body[:min(len(body), base64Line)]
		mail.WriteString(line + "\r\n")
		body = body[len(line):]
	}
	return []byte(mail.String())
}

// maxSubject is the most characters of a post's subject that the subject of
// the mail repeats.
const maxSubject = 100

// subjectText is the subject of a post as it follows "Post to <group>:" in
// the mail, with the blank before it. The result is ASCII, and line breaks
// only fold it: a subject with other characters is encoded (RFC 2047).
func subjectText(subject string) string {
	if decoded, err := new(mime.WordDecoder).DecodeHeader(subject); err == nil {
		subject = decoded
	}
	subject = strings.ToValidUTF8(subject, "?")
	if runes := []rune(subject); len(runes) > maxSubject {
		subject = string(runes[:maxSubject]) + "..."
	}
	encoded := mime.QEncoding.Encode("utf-8", subject)
	if encoded == subject {
		return " " + subject
	}
	// RFC 2047 section 2 limits a line with an encoded word to 76 bytes.
	return "\r\n " + strings.ReplaceAll(encoded, "?= =?", "?=\r\n =?")
}
