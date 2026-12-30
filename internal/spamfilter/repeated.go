package spamfilter

import (
	"bytes"
	"crypto/sha256"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"gonn/internal/articletext"
)

const (
	bodyQuiet   = 2 * time.Hour
	senderQuiet = 30 * time.Minute
	hostQuiet   = time.Hour
	// minLetters is how many letters and digits a text must have to count.
	minLetters = 40
	// maxField is how much of a header field is decoded.
	maxField = 1000
)

// findBody counts the articles with the same text by their arrival.
func findBody(s *subject) (count, limit int, hit bool) {
	limit = s.settings.BodyLimit
	if s.Parsed.Headers.Get("References") != "" {
		limit = s.settings.BodyFollowupLimit
	}
	if s.isControl() {
		return 0, limit, false
	}
	b := newKeyBuffer(s.filter.key, Body)
	defer b.release()
	if letters := b.addLetters(s.text()); letters < minLetters {
		return 0, limit, false
	}
	count = s.count(s.filter.body, b.sum(), s.Arrived)
	return count, limit, count > limit
}

// findSender counts the articles with the same sender, subject and number of
// lines by their date.
func findSender(s *subject) (count, limit int, hit bool) {
	limit = s.settings.SenderLimit
	if s.isControl() {
		return 0, limit, false
	}
	b := newKeyBuffer(s.filter.key, Sender)
	defer b.release()
	b.add(sender(s.Parsed.Headers.Get("From")))
	b.add(series(s.Parsed.Headers.Get("Subject")))
	b.add(strconv.Itoa(s.lines()))
	count = s.count(s.filter.sender, b.sum(), s.Parsed.PostedAt)
	return count, limit, count > limit
}

// findHost counts the articles with the same author, as the injecting site tells
// it, and number of lines by their date.
func findHost(s *subject) (count, limit int, hit bool) {
	limit = s.settings.HostLimit
	if s.isControl() {
		return 0, limit, false
	}
	site, name := s.author()
	if name == "" {
		return 0, limit, false
	}
	b := newKeyBuffer(s.filter.key, Host)
	defer b.release()
	b.add(site)
	b.add(name)
	b.add(strconv.Itoa(s.lines()))
	count = s.count(s.filter.host, b.sum(), s.Parsed.PostedAt)
	return count, limit, count > limit
}

// count counts the article in a table, until an undo.
func (s *subject) count(t *table, k key, date time.Time) int {
	count := t.add(k, date, s.Arrived)
	s.onUndo(func() { t.undo(k, date) })
	return count
}

func (s *subject) isControl() bool {
	return len(s.Parsed.Headers.Values("Control")) != 0
}

// lines returns the number of lines of the body as it came. The header field
// Lines may say anything.
func (s *subject) lines() int {
	if !s.counted {
		_, body, _ := bytes.Cut(s.Raw, []byte("\r\n\r\n"))
		s.bodyLines, s.counted = bytes.Count(body, []byte("\n")), true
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
	if strings.Contains(subject, "=?") {
		subject = articletext.DecodeField("Subject", []byte(subject[:min(len(subject), maxField)]))
	}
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
	info := headers.Get("Injection-Info")
	site, parameter := articletext.Parameters([]byte(info[:min(len(info), 4*maxField)]))
	if account := strings.TrimSpace(parameter("posting-account")); account != "" {
		return site, "account " + account
	}
	return site, hostOf(site, parameter("posting-host"))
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

// fold returns the form of a letter or digit that is the same in upper and lower
// case, and 0 for any other character. It goes by way of the upper case, since
// some letters, such as the Greek sigma, have two forms in lower case.
func fold(r rune) rune {
	if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
		return 0
	}
	return unicode.ToLower(unicode.ToUpper(r))
}

// addLetters adds the letters and digits of a text in lower case, without those
// of quoted lines, and returns their number.
func (b *keyBuffer) addLetters(text string) (letters int) {
	// Few letters grow in lower case. For those append makes the room.
	content := slices.Grow(b.content, len(text))
	for text != "" {
		var line string
		line, text, _ = strings.Cut(text, "\n")
		if strings.HasPrefix(strings.TrimLeft(line, " \t"), ">") {
			continue
		}
		for _, r := range line {
			if int(r) < len(folded) {
				r = folded[r]
			} else {
				r = fold(r)
			}
			switch {
			case r == 0:
				continue
			case r < utf8.RuneSelf:
				content = append(content, byte(r))
			default:
				content = utf8.AppendRune(content, r)
			}
			letters++
		}
	}
	b.content = content
	return letters
}
