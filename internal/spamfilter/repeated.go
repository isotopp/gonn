package spamfilter

import (
	"bytes"
	"crypto/sha256"
	"net/netip"
	"net/textproto"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/articletext"
)

const (
	bodyQuiet   = 2 * time.Hour
	senderQuiet = 30 * time.Minute
	hostQuiet   = time.Hour
	// minLetters is how many letters and digits a text must have to count.
	minLetters = 40
)

// Quiet is the time after which a check that counts articles begins again. It is 0 for
// the others.
func (c Check) Quiet() time.Duration {
	switch c {
	case Body:
		return bodyQuiet
	case Sender:
		return senderQuiet
	case Host:
		return hostQuiet
	}
	return 0
}

// findBody counts the articles with the same text by their arrival.
func findBody(s *subject) finding {
	limit := s.settings.BodyLimit
	if s.Parsed.Headers.Get("References") != "" {
		limit = s.settings.BodyFollowupLimit
	}
	if s.isControl() {
		return finding{}
	}
	size := len(s.rawBody())
	binary := s.binary().hit
	if binary && size > maxCompared && !s.wantsText() {
		// The parts of a file may all have the same greeting.
		return finding{}
	}
	b := newKeyBuffer(s.filter.key, Body)
	defer b.release()
	// The size of a binary says nothing about the text around it.
	if size > maxCompared && !binary {
		b.add(strconv.Itoa(size))
	}
	texts, others := s.compared()
	letters := b.addLetters(texts[:others], binary)
	if letters < minLetters {
		// A plain text such as "Hello" may stand before the real one in HTML.
		letters += b.addLetters(texts[others:], binary)
	}
	if letters < minLetters {
		if !s.hidesText(texts) {
			return finding{}
		}
		// The text may be behind what was read. The beginning as it came is the same in
		// all copies, and has a short text or a picture in it.
		b.add(strconv.Itoa(size))
		b.add(withoutBoundaries(s.rawBody()[:maxCompared]))
	}
	return counted(s.count(s.filter.body, b.sum(), s.Arrived), limit)
}

// withoutBoundaries returns a text without the lines that can stand between the parts
// of an article. Programs make a new one for each article.
func withoutBoundaries(text []byte) string {
	var rest strings.Builder
	for line := range bytes.Lines(text) {
		if !bytes.HasPrefix(line, []byte("--")) {
			rest.Write(line)
		}
	}
	return rest.String()
}

// hidesText reports whether the text of an article may be behind the beginning of
// its body, from which these texts are. A beginning that is mostly quoted does not
// count, since many may answer the same article with a word. Nor do groups for
// binaries, where the parts of a file can begin alike.
func (s *subject) hidesText(texts []byte) bool {
	if len(s.rawBody()) <= maxCompared || !s.wantsText() {
		return false
	}
	quoted := 0
	for line := range bytes.Lines(texts) {
		if isQuoted(line) {
			quoted += len(line)
		}
	}
	// Text in quoted-printable can have a third of the size once it is decoded.
	return quoted < maxCompared/4
}

// findSender counts the articles with the same sender, subject and number of
// lines by their date.
func findSender(s *subject) finding {
	if s.isControl() {
		return finding{}
	}
	b := newKeyBuffer(s.filter.key, Sender)
	defer b.release()
	b.add(sender(s.Parsed.Headers.Get("From")))
	b.add(series(headerText(s.Parsed.Headers, "Subject")))
	b.add(strconv.Itoa(s.lines()))
	return counted(s.count(s.filter.sender, b.sum(), s.Parsed.PostedAt), s.settings.SenderLimit)
}

// findHost counts the articles with the same author, as the injecting site tells
// it, and number of lines by their date.
func findHost(s *subject) finding {
	if s.isControl() {
		return finding{}
	}
	site, name := s.author()
	if name == "" {
		return finding{}
	}
	b := newKeyBuffer(s.filter.key, Host)
	defer b.release()
	b.add(site)
	b.add(name)
	b.add(strconv.Itoa(s.lines()))
	return counted(s.count(s.filter.host, b.sum(), s.Parsed.PostedAt), s.settings.HostLimit)
}

// count counts the article in a table, until an undo.
func (s *subject) count(t *table, k key, date time.Time) int {
	s.repeated = k
	if s.looking {
		return t.next(k, date)
	}
	count, before := t.add(k, date, s.Arrived)
	s.onUndo(func() { t.undo(k, date, count, before) })
	return count
}

func (s *subject) isControl() bool {
	return len(s.Parsed.Headers.Values("Control")) != 0
}

// lines returns the number of lines of the body as it came. The header field
// Lines may say anything.
func (s *subject) lines() int {
	if !s.counted {
		s.bodyLines, s.counted = bytes.Count(s.rawBody(), []byte("\n")), true
	}
	return s.bodyLines
}

// sender returns the address in a From field. The name next to it does not
// matter.
func sender(from string) string {
	_, address := articletext.SplitAuthor(from)
	if address == "" {
		address = from
	}
	return strings.ToLower(address)
}

// series returns a subject without the digits at its end, with which a flood
// numbers its articles.
func series(subject string) string {
	return strings.TrimRightFunc(subject, func(r rune) bool { return unicode.IsDigit(r) || unicode.IsSpace(r) })
}

// author returns the site that injected the article, and whom it names as the
// author: an account, or else a host. The name is empty if the site says nothing
// about the author.
func (s *subject) author() (site, name string) {
	headers := s.Parsed.Headers
	if len(headers.Values("Injection-Info")) == 0 {
		// Before RFC 5536, sites had a field for the host alone.
		if path := s.Parsed.Path; len(path) > 0 {
			site = strings.ToLower(path[len(path)-1])
		}
		return site, hostOf(site, headers.Get("NNTP-Posting-Host"))
	}
	site, account, host := injectionInfo(headers)
	if account != "" {
		return site, "account " + account
	}
	return site, hostOf(site, host)
}

// injectionInfo returns the site that injected an article, in lower case, and the
// account and the host that it names for the author, each empty if it does not
// (RFC 5536 section 3.2.8).
func injectionInfo(headers textproto.MIMEHeader) (site, account, host string) {
	// The values are cut and not the field, or a long one would hide those behind it.
	site, parameter := articletext.Parameters([]byte(headers.Get("Injection-Info")))
	value := func(name string) string {
		text := strings.TrimSpace(parameter(name))
		return text[:min(len(text), maxField)]
	}
	return site, value("posting-account"), value("posting-host")
}

// hostOf returns the name for the author at a posting host, which is a host name,
// an address, or both with a colon between them. It is empty if the host is the
// site itself, as with a web interface that posts for all its users.
func hostOf(site, host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	name, address := host, host
	if _, err := netip.ParseAddr(host); err != nil {
		name, address, _ = strings.Cut(host, ":")
	}
	ip, _ := netip.ParseAddr(address)
	if site == "" || host == "" || name == site || name == "localhost" || ip.IsLoopback() {
		return ""
	}
	return "host " + host
}

// keyBuffer collects what a key is made of. The hash is SHA-256 over the key of
// the site and the content, and only half of it is used, so what follows the
// content cannot be guessed from it (as with SHA-512/256).
type keyBuffer struct{ content []byte }

var keyBuffers = sync.Pool{New: func() any { return new(keyBuffer) }}

func newKeyBuffer(secret []byte, check Check) *keyBuffer {
	b := keyBuffers.Get().(*keyBuffer)
	b.content = append(b.content[:0], secret...)
	b.add(string(check))
	return b
}

func (b *keyBuffer) release() {
	keyBuffers.Put(b)
}

// add adds a value, with its length so that two values cannot pass for others.
func (b *keyBuffer) add(value string) {
	b.content = strconv.AppendInt(b.content, int64(len(value)), 10)
	b.content = append(b.content, ' ')
	b.content = append(b.content, value...)
}

func (b *keyBuffer) sum() (k key) {
	sum := sha256.Sum256(b.content)
	copy(k[:], sum[:])
	return k
}

// folded has the comparable form of the characters of the smaller scripts, up to
// Arabic, since the tables of unicode are slow.
var folded = func() (letters [0x800]rune) {
	for r := range letters {
		letters[r] = fold(rune(r))
	}
	return letters
}()

// asciiLetters has the same for ASCII, with a count of 0 for what is no letter or
// digit.
var asciiLetters = func() (letters [utf8.RuneSelf]struct {
	count int
	lower byte
}) {
	for c := range letters {
		if r := fold(rune(c)); r != 0 {
			letters[c].count, letters[c].lower = 1, byte(r)
		}
	}
	return letters
}()

// fold returns the form of a letter or digit that is the same in upper and lower
// case, and 0 for any other character. It goes by way of the upper case, since
// some letters, such as the Greek sigma, have two forms in lower case.
func fold(r rune) rune {
	if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
		return 0
	}
	return unicode.ToLower(unicode.ToUpper(r))
}

// isQuoted reports whether a line begins with ">", after any blanks and characters
// that nobody sees.
func isQuoted(line []byte) bool {
	for len(line) > 0 {
		r, size := utf8.DecodeRune(line)
		if r > ' ' && (r < 0x7F || r >= 0xA0) && r != '\uFEFF' {
			return r == '>'
		}
		line = line[size:]
	}
	return false
}

// isLongBase64 reports whether a line may be one of a binary in base64.
func isLongBase64(line []byte) bool {
	line = trimBlanks(bytes.TrimSuffix(line, []byte("\r")))
	_, _, ok := isBase64(line)
	return ok && len(line) >= minBase64Line
}

// addLetters adds the letters and digits of a text in lower case, without those
// of quoted lines, and returns their number. In an article with a binary, long lines
// of base64 are left out too.
func (b *keyBuffer) addLetters(text []byte, binary bool) (letters int) {
	// Few letters grow in lower case. For those append makes the room.
	content := slices.Grow(b.content, len(text)+utf8.UTFMax)
	for len(text) > 0 {
		line := text
		if end := bytes.IndexByte(text, '\n'); end >= 0 {
			line, text = text[:end], text[end+1:]
		} else {
			text = nil
		}
		if isQuoted(line) || binary && isLongBase64(line) {
			continue
		}
		for len(line) > 0 {
			// A run of ASCII is written without a branch for each character: one
			// that is no letter is written over by the next.
			content = slices.Grow(content, len(line)+1)
			run, end, i := content[:cap(content)], len(content), 0
			for ; i < len(line) && line[i] < utf8.RuneSelf; i++ {
				c := asciiLetters[line[i]]
				run[end] = c.lower
				end += c.count
			}
			letters += end - len(content)
			content, line = run[:end], line[i:]
			for len(line) > 0 && line[0] >= utf8.RuneSelf {
				r, size := utf8.DecodeRune(line)
				line = line[size:]
				if int(r) < len(folded) {
					r = folded[r]
				} else {
					r = fold(r)
				}
				if r != 0 {
					content = utf8.AppendRune(content, r)
					letters++
				}
			}
		}
	}
	b.content = content
	return letters
}
