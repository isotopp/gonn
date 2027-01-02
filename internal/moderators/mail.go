package moderators

import (
	"bytes"
	"cmp"
	"crypto/rand"
	"encoding/base64"
	"mime"
	netmail "net/mail"
	"net/textproto"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/articletext"
	"github.com/isotopp/gonn/internal/groups"
)

// Mail returns the mail that takes a post to the moderator of group, in the
// group's submission form. from and to have passed submission.CheckAddress;
// site is the site's Path identity, and headers are those of the post.
func Mail(group groups.Group, from, to, site string, post []byte, headers textproto.MIMEHeader, now time.Time) []byte {
	if group.SubmissionForm() == groups.SubmissionPlain {
		return plainMail(from, to, site, post, headers)
	}
	return wrappedMail(group.Name, from, to, post, headers, now)
}

// plainMail is the post from the site, as a mailing list sends it, so that
// it passes DMARC whatever the poster's domain asks (ADR 0002 of the
// moderator-mail-headers epic): From is "<poster> via <site>" at from,
// Reply-To leads to the poster, and X-Original-From keeps the post's From.
// The post's own fields of these names are dropped, and those that only mail
// has; every other field and the body stay as they are. A To field goes in front if the post has none:
// RFC 5322 does not ask for it, but mail without To is often taken for spam.
func plainMail(from, to, site string, post []byte, headers textproto.MIMEHeader) []byte {
	var mail strings.Builder
	if len(headers.Values("To")) == 0 {
		mail.WriteString("To: " + to + "\r\n")
	}
	poster := addresses(headers, "From")
	name := site
	if len(poster) != 0 {
		name = cmp.Or(poster[0].Name, poster[0].Address) + " via " + site
	}
	mail.WriteString(field("From", []*netmail.Address{{Name: name, Address: from}}))
	mail.WriteString(replyTo(headers))
	if len(poster) != 0 {
		mail.WriteString(field("X-Original-From", poster))
	}
	header, body, _ := bytes.Cut(post, []byte("\r\n\r\n"))
	keep := true
	for line := range bytes.SplitSeq(header, []byte("\r\n")) {
		// A continuation line belongs to the field before it.
		if len(line) == 0 || (line[0] != ' ' && line[0] != '\t') {
			name, _, _ := bytes.Cut(line, []byte(":"))
			keep = !leftOut(string(bytes.TrimRight(name, " \t")))
		}
		if keep {
			mail.Write(line)
			mail.WriteString("\r\n")
		}
	}
	mail.WriteString("\r\n")
	mail.Write(body)
	return []byte(mail.String())
}

// replacedFields are the fields of a post that a plain mail writes itself.
var replacedFields = []string{"From", "Reply-To", "X-Original-From"}

// mailFields are fields that no article needs. A mail server may send mail to
// their addresses, or a filter may take the mail for a forged one. To and Cc stay,
// since they tell the moderator that the post went out as mail too.
var mailFields = []string{"Bcc", "Sender", "Return-Path", "Authentication-Results", "DKIM-Signature"}

func leftOut(name string) bool {
	const resent = "Resent-" // There are several.
	return len(name) >= len(resent) && strings.EqualFold(name[:len(resent)], resent) ||
		slices.ContainsFunc(slices.Concat(replacedFields, mailFields), func(field string) bool { return strings.EqualFold(field, name) })
}

// base64Line is the length of a line of base64 (RFC 2045 section 6.8).
const base64Line = 76

// wrappedMail is a mail of the site with the post as its body. In base64,
// no mail server on the way can change a byte of the post. There is no
// Auto-Submitted field, since software that takes submissions may drop mail
// that has it. Reply-To leads the moderator's answer to the poster.
func wrappedMail(group, from, to string, post []byte, headers textproto.MIMEHeader, now time.Time) []byte {
	_, domain, _ := strings.Cut(from, "@")
	var mail strings.Builder
	mail.WriteString("From: " + from + "\r\n" +
		"To: " + to + "\r\n" +
		"Subject: Post to " + group + ":" + subjectText(headers.Get("Subject")) + "\r\n" +
		"Date: " + now.UTC().Format(time.RFC1123Z) + "\r\n" +
		"Message-ID: <" + rand.Text() + "@" + domain + ">\r\n" +
		replyTo(headers) +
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

// maxLine is the longest line gonn writes in the header of a mail (RFC 5322
// section 2.1.1).
const maxLine = 78

// replyTo is the Reply-To field that leads an answer to the poster: the
// post's own Reply-To if it parses, else its From. It is written from the
// parsed addresses, so nothing of the post but the addresses gets into the
// mail. It is "" if neither field parses.
func replyTo(headers textproto.MIMEHeader) string {
	list := addresses(headers, "Reply-To")
	if list == nil {
		list = addresses(headers, "From")
	}
	if list == nil {
		return ""
	}
	return field("Reply-To", list)
}

// addresses parses the field name of headers as an address list. It is nil
// if the field is missing or does not parse.
func addresses(headers textproto.MIMEHeader, name string) []*netmail.Address {
	values := headers.Values(name)
	if len(values) != 1 {
		return nil
	}
	list, err := articletext.ParseAddresses(values[0])
	if err != nil || len(list) == 0 {
		return nil
	}
	return list
}

// field writes a header field with the addresses, ended by CRLF. Names are
// quoted or encoded as RFC 5322 and RFC 2047 ask, so the field is ASCII
// without control characters. It is folded before single blanks, where
// unfolding gives the same field back, so that its lines stay within maxLine
// unless an address alone is longer.
func field(name string, list []*netmail.Address) string {
	parts := make([]string, len(list))
	for i, address := range list {
		parts[i] = foldable(address)
	}
	var out strings.Builder
	out.WriteString(name + ":")
	line := len(name + ":") // The length of the last line.
	for i, word := range strings.Split(strings.Join(parts, ", "), " ") {
		if i > 0 && word != "" && line+1+len(word) > maxLine {
			out.WriteString("\r\n")
			line = 0
		}
		out.WriteString(" " + word)
		line += 1 + len(word)
	}
	out.WriteString("\r\n")
	return out.String()
}

// longestWord is the most a piece of an address may have between blanks for
// field to fold it within maxLine, after the longest field name it writes.
const longestWord = maxLine - len("X-Original-From: ")

// foldable is the address as RFC 5322 writes it, with a name that has a piece
// too long to fold instead written as encoded words (RFC 2047), which field
// can fold between.
func foldable(address *netmail.Address) string {
	text := address.String()
	if address.Name == "" || !slices.ContainsFunc(strings.Split(text, " "), func(word string) bool { return len(word) > longestWord }) {
		return text
	}
	// Each word holds at most 36 bytes of the name, 48 in base64, so that
	// with its 12 bytes of frame it is no longer than longestWord, and within
	// the 75 bytes of RFC 2047 section 2. A character is not split.
	var words []string
	for rest := address.Name; rest != ""; {
		n := min(len(rest), 36)
		for n < len(rest) && !utf8.RuneStart(rest[n]) {
			n--
		}
		words = append(words, "=?utf-8?b?"+base64.StdEncoding.EncodeToString([]byte(rest[:n]))+"?=")
		rest = rest[n:]
	}
	return strings.Join(words, " ") + " " + (&netmail.Address{Address: address.Address}).String()
}
