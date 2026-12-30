// Package nntpwire reads the NNTP wire format: dot-stuffed article data
// blocks and command tokens. Both the server sessions and the outbound
// client use it.
package nntpwire

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"strings"
)

// BufferSize is the read buffer size of an NNTP connection.
const BufferSize = 4096

// ReadArticle returns these errors after consuming the whole data block, so
// the session can reply and continue. ErrArticleFraming wins if both hold: a
// badly framed block is not the article the sender meant, so its size says
// nothing about that article.
var (
	ErrArticleTooLarge = errors.New("article exceeds the size limit")
	ErrArticleFraming  = errors.New("invalid article framing")
	// ErrArticleEnd is an ErrArticleFraming after which the session must reply
	// and end. The final dot came after a line that ended in a bare LF. That
	// ends no line in NNTP, so the sender may have meant the dot, and all that
	// follows, as part of the article. It wins over the other two.
	ErrArticleEnd = fmt.Errorf("%w, and its end is unclear", ErrArticleFraming)
)

// TooLargeError is the ErrArticleTooLarge that ReadArticle returns.
type TooLargeError struct {
	// Header is the article's header with the empty line after it, or nil if
	// that did not fit in the limit either.
	Header []byte
}

func (e *TooLargeError) Error() string { return ErrArticleTooLarge.Error() }
func (e *TooLargeError) Unwrap() error { return ErrArticleTooLarge }

// tooLarge is the error for an article of which read is what fits the limit.
func tooLarge(read []byte) error {
	end := bytes.Index(read, []byte("\r\n\r\n"))
	if end < 0 {
		return &TooLargeError{}
	}
	return &TooLargeError{Header: bytes.Clone(read[:end+4])}
}

// ReadArticle consumes a whole NNTP data block, including rejected blocks,
// and returns only the original article bytes. An I/O error before the final
// dot leaves the session out of sync and must close the connection.
func ReadArticle(reader *bufio.Reader, maxBytes int) ([]byte, error) {
	var article []byte
	var rejection error
	continued, previousCR := false, false
	bareLF := false // The line before ended in a bare LF.
	for {
		part, err := reader.ReadSlice('\n')
		complete := err == nil
		if !complete && !errors.Is(err, bufio.ErrBufferFull) {
			return nil, err
		}
		if !continued && complete && bytes.Equal(part, []byte(".\r\n")) {
			if bareLF {
				return nil, ErrArticleEnd
			}
			return article, rejection
		}
		if complete {
			bareLF = !bytes.HasSuffix(part, []byte("\r\n")) && !(previousCR && len(part) == 1)
		}

		// Only bad framing needs no further look: it can still follow the
		// size limit, and wins over it.
		if rejection != ErrArticleFraming {
			stuffed := !continued && part[0] == '.'
			switch {
			case !validArticleFragment(part, complete, previousCR), stuffed && (len(part) < 2 || part[1] != '.'):
				rejection, article = ErrArticleFraming, nil
			case rejection == nil:
				if stuffed {
					part = part[1:]
				}
				if len(part) > maxBytes-len(article) {
					rejection, article = tooLarge(article), nil
				} else {
					article = append(article, part...)
				}
			}
		}
		continued = !complete
		previousCR = !complete && part[len(part)-1] == '\r'
	}
}

// A large line may break at the buffer boundary, including between CR and LF.
func validArticleFragment(part []byte, complete, previousCR bool) bool {
	if previousCR {
		return complete && len(part) == 1
	}
	if complete {
		if !bytes.HasSuffix(part, []byte("\r\n")) {
			return false
		}
		part = part[:len(part)-2]
	} else if part[len(part)-1] == '\r' {
		part = part[:len(part)-1]
	}
	return !bytes.ContainsAny(part, "\x00\r")
}

// SplitToken splits value at the first space or tab into the leading token
// and the rest after that one separator.
func SplitToken(value string) (token, rest string) {
	if index := strings.IndexAny(value, " \t"); index >= 0 {
		return value[:index], value[index+1:]
	}
	return value, ""
}

// ValidMessageID reports whether id has the syntax of a message-id in NNTP
// commands (RFC 3977 section 9.8). It allows more than article.ValidMessageID
// does: "<x.y>" is a valid argument, but no article can have it.
func ValidMessageID(id string) bool {
	if len(id) < 3 || len(id) > 250 || id[0] != '<' || id[len(id)-1] != '>' {
		return false
	}
	return strings.IndexFunc(id[1:len(id)-1], func(r rune) bool {
		return r < '!' || r > '~' || r == '>'
	}) < 0
}
