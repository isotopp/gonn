package readerapi

import (
	"encoding/base64"
	"mime/quotedprintable"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/article"
)

const (
	// maxHeaderLine is how long a header line becomes at most, if it has
	// blanks to fold at (RFC 5322 section 2.1.1, RFC 2047 section 2).
	maxHeaderLine = 76
	// maxLine is the longest line of an article without its CRLF (RFC 5322
	// section 2.1.1), and of an unfolded References field (RFC 5537 section
	// 3.4.4).
	maxLine = 998
	// flowedWidth is how many characters of a paragraph are in a line, if
	// its words allow.
	flowedWidth = 72
	// maxSignatureLine is how many characters a line of a signature has at
	// most to stay whole.
	maxSignatureLine = 80
	// maxEncoded is the length of the text in an encoded word. With the rest
	// of the word and the name of a field it stays below maxHeaderLine.
	maxEncoded = 52
)

// draft is an article to post. gonn adds Path, Date and the traces of the
// injection.
type draft struct {
	messageID string
	// from is a whole From value, as mailbox makes it, and subject a plain
	// text of one line.
	from, subject string
	newsgroups    []string
	followupTo    []string
	references    []string
	// control is empty but for a control article.
	control string
	text    string
	// sevenBit leaves no 8-bit text in the article. Not all mail servers
	// take such text.
	sevenBit bool
}

// raw gives the article with CRLF line ends. No value can start another
// field: the names of groups and the Message-IDs are valid ones, and the
// others have no line breaks, which field would also take out.
func (d draft) raw() []byte {
	var out strings.Builder
	field := func(name, value string) {
		if value != "" {
			out.WriteString(foldField(name, value))
		}
	}
	field("Message-ID", d.messageID)
	field("From", d.from)
	field("Newsgroups", strings.Join(d.newsgroups, ","))
	field("Followup-To", strings.Join(d.followupTo, ","))
	field("Subject", encodeSubject(d.subject))
	field("Control", d.control)
	field("References", strings.Join(d.references, " "))
	// Statistics of newsreaders count the name, and leave out the comment. It
	// has no version, since web.show-version may keep that from strangers.
	field("User-Agent", "gonn (https://github.com/isotopp/gonn)")
	lines := flow(d.text)
	ascii := isASCII(d.text)
	encoding := "8bit"
	switch {
	case !ascii && d.sevenBit || slices.ContainsFunc(lines, func(line string) bool { return len(line) > maxLine }):
		encoding = "quoted-printable"
	case ascii:
		encoding = "7bit"
	}
	field("MIME-Version", "1.0")
	field("Content-Type", "text/plain; charset=utf-8; format=flowed")
	field("Content-Transfer-Encoding", encoding)
	out.WriteString("\r\n")
	body := strings.Join(lines, "\r\n") + "\r\n"
	if encoding == "quoted-printable" {
		writer := quotedprintable.NewWriter(&out)
		// A strings.Builder does not fail.
		_, _ = writer.Write([]byte(body))
		_ = writer.Close()
	} else {
		out.WriteString(body)
	}
	return []byte(out.String())
}

func isASCII(text string) bool {
	return !strings.ContainsFunc(text, func(r rune) bool { return r >= utf8.RuneSelf })
}

// foldField gives a header field with its CRLF, folded where a single blank
// stands between two words. Folding elsewhere could make a line of blanks,
// which no article may have.
func foldField(name, value string) string {
	value = strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == 0 {
			return -1
		}
		return r
	}, value)
	var out strings.Builder
	out.WriteString(name + ":")
	column := len(name) + 1
	write := func(word string) {
		if column > len(name)+1 && column+1+len(word) > maxHeaderLine {
			out.WriteString("\r\n")
			column = 0
		}
		out.WriteString(" " + word)
		column += 1 + len(word)
	}
	start := 0
	for i := 1; i+1 < len(value); i++ {
		if value[i] == ' ' && value[i-1] != ' ' && value[i+1] != ' ' {
			write(value[start:i])
			start = i + 1
		}
	}
	write(value[start:])
	return out.String() + "\r\n"
}

// mailbox gives the value of From. The name stays a name, whatever is in it.
func (p postIdentity) mailbox() string {
	name := strings.TrimSpace(p.Name)
	switch {
	case name == "":
		return p.Address
	case needsEncoding(name):
		name = encodeWords(name)
	case strings.ContainsFunc(name, func(r rune) bool { return !isAlphanumeric(r) && r != ' ' && r != '-' }):
		name = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(name) + `"`
	}
	return name + " <" + p.Address + ">"
}

func isAlphanumeric(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
}

// encodeSubject leaves "Re: " readable, since not every program that sorts
// subjects decodes them first.
func encodeSubject(subject string) string {
	if !needsEncoding(subject) {
		return subject
	}
	if rest, reply := strings.CutPrefix(subject, "Re: "); reply {
		return "Re: " + encodeWords(rest)
	}
	return encodeWords(subject)
}

// needsEncoding reports whether a text cannot be in a header as it is: it is
// not ASCII, or a reader would decode something in it.
func needsEncoding(text string) bool { return !isASCII(text) || strings.Contains(text, "=?") }

// encodeWords gives a text as encoded words of RFC 2047, in the shorter one
// of the two encodings. They use only characters that may also stand in the
// name of a mailbox (section 5, rule 3), and no character is split.
func encodeWords(text string) string {
	plain := func(r rune) bool { return isAlphanumeric(r) || r == ' ' || strings.ContainsRune("!*+-/", r) }
	quotedLength := func(r rune) int {
		if plain(r) {
			return 1
		}
		return 3 * utf8.RuneLen(r)
	}
	quoted := 0
	for _, r := range text {
		quoted += quotedLength(r)
	}
	useQuoted := quoted <= base64.StdEncoding.EncodedLen(len(text))

	var words []string
	var word []byte
	length := 0 // of word when it is quoted
	end := func() {
		if len(word) == 0 {
			return
		}
		if !useQuoted {
			words = append(words, "=?UTF-8?B?"+base64.StdEncoding.EncodeToString(word)+"?=")
		} else {
			var encoded strings.Builder
			for _, c := range word {
				switch {
				case c == ' ':
					encoded.WriteByte('_')
				case plain(rune(c)):
					encoded.WriteByte(c)
				default:
					const digits = "0123456789ABCDEF"
					encoded.Write([]byte{'=', digits[c>>4], digits[c&15]})
				}
			}
			words = append(words, "=?UTF-8?Q?"+encoded.String()+"?=")
		}
		word, length = nil, 0
	}
	for _, r := range text {
		next := length + quotedLength(r)
		if !useQuoted {
			next = base64.StdEncoding.EncodedLen(len(word) + utf8.RuneLen(r))
		}
		if next > maxEncoded {
			end()
		}
		word = utf8.AppendRune(word, r)
		length += quotedLength(r)
	}
	end()
	return strings.Join(words, " ")
}

// followUpReferences gives the References of an answer, from those of the
// article it answers and that one's own Message-ID. While the field would be
// longer than 998 characters, it takes out the second ID, so that the first
// one and the last two stay (RFC 5537 section 3.4.4).
func followUpReferences(references, parent string) []string {
	var ids []string
	seen := map[string]bool{parent: true}
	for id := range strings.FieldsSeq(strings.NewReplacer("<", " <", ">", "> ").Replace(references)) {
		if article.ValidMessageID(id) && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	ids = append(ids, parent)
	length := len("References:")
	for _, id := range ids {
		length += 1 + len(id)
	}
	second := 1
	for ; length > maxLine && second < len(ids)-2; second++ {
		length -= 1 + len(ids[second])
	}
	return slices.Delete(ids, 1, second)
}

// cleanText gives what a user typed as it can be in an article: with line
// feeds as line ends, and without the control characters that articletext
// would not show either.
func cleanText(text string) string {
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(strings.TrimPrefix(text, "\uFEFF"))
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cc, r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, text)
}

// maxQuoteLevel is how many marks of a quotation flow repeats in each line of a
// paragraph. Further ones are text.
const maxQuoteLevel = 100

// flow gives the lines of a text in the format of RFC 3676. A line of the
// text is a paragraph. A long one goes on in the next line, after a blank at
// the end. So a user's own blanks there have to go, but for those of the line
// before a signature.
//
// The lines of a signature stay whole up to maxSignatureLine: readers that do
// not know the format would show more lines than the user wrote.
//
// A ">" at the start of a line is a mark of a quotation, with at most one
// blank after it, as in text that does not flow.
func flow(text string) []string {
	const signatureSeparator = "-- "
	var lines []string
	paragraphs := strings.Split(strings.TrimRight(cleanText(text), "\n"), "\n")
	// A reader takes the last separator (articletext).
	separator := len(paragraphs)
	for i, paragraph := range paragraphs {
		if paragraph == signatureSeparator {
			separator = i
		}
	}
	for i, paragraph := range paragraphs {
		level := 0
		for level < maxQuoteLevel && strings.HasPrefix(paragraph, ">") {
			paragraph = strings.TrimPrefix(paragraph[1:], " ")
			level++
		}
		marks := strings.Repeat(">", level)
		if paragraph != signatureSeparator {
			paragraph = strings.TrimRight(paragraph, " ")
		}
		for first := true; first || paragraph != ""; first = false {
			end := len(paragraph)
			if i < separator || longerThan(paragraph, maxSignatureLine) {
				end = lineEnd(paragraph)
			}
			line := paragraph[:end]
			paragraph = paragraph[end:]
			// The blank that is put before a line here is no part of it
			// (section 4.4).
			if level > 0 && line != "" || strings.HasPrefix(line, " ") || strings.HasPrefix(line, ">") || strings.HasPrefix(line, "From ") {
				line = " " + line
			}
			lines = append(lines, marks+line)
		}
	}
	return lines
}

// longerThan reports whether text has more than width characters. It reads no more of
// a long text than it needs, since flow asks once for each line of it.
func longerThan(text string, width int) bool {
	return len(text) > width && utf8.RuneCountInString(text[:min(len(text), (width+1)*utf8.UTFMax)]) > width
}

// lineEnd says how many bytes of a paragraph are in its next line: up to the
// last blank within flowedWidth characters, or the first one after a longer
// word. A line that would look like the one before a signature goes on.
func lineEnd(paragraph string) int {
	if !longerThan(paragraph, flowedWidth) {
		return len(paragraph)
	}
	end, width := 0, 0
	for i, r := range paragraph {
		width++
		if width > flowedWidth && end > 0 {
			return end
		}
		if r == ' ' && paragraph[:i+1] != "-- " {
			end = i + 1
		}
	}
	return len(paragraph)
}
