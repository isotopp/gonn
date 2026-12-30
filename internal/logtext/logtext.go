// Package logtext cuts what others wrote to a length that is fit for the log.
// A value of an article can be as long as the article.
package logtext

import (
	"strconv"
	"unicode/utf8"
)

const (
	// maxValue is the most of a value from an article that the log shows.
	maxValue = 200
	// maxError is the most of an error that may have such a value in it. It has
	// room for the words around one.
	maxError = 300
	// mark is at the end of what was cut.
	mark = "…"
)

// Cut returns the start of text that has at most size bytes and ends with a
// whole character.
func Cut(text string, size int) string {
	if len(text) <= size {
		return text
	}
	for size > 0 && !utf8.RuneStart(text[size]) {
		size--
	}
	return text[:size]
}

// Value returns a value from an article for the log: as it is, or its first 200
// bytes with a mark. A character that a quoted value shows as an escape
// sequence, such as a control character, counts with the length of that.
func Value(value string) string { return cutQuoted(value, maxValue) }

func cutQuoted(text string, most int) string {
	fits, size := 0, 0 // The bytes of text that fit with the mark, and what is shown of text.
	for at := 0; at < len(text); {
		_, width := utf8.DecodeRuneInString(text[at:])
		size += len(strconv.Quote(text[at:at+width])) - len(`""`)
		at += width
		if size > most {
			return text[:fits] + mark
		}
		if size <= most-len(mark) {
			fits = at
		}
	}
	return text
}

// Error returns err, with its text cut to 300 bytes if it is longer. What was in
// err can still be found with errors.Is and errors.As.
func Error(err error) error {
	if err == nil {
		return nil
	}
	if text := err.Error(); len(text) > maxValue {
		if short := cutQuoted(text, maxError); short != text {
			return cutError{short, err}
		}
	}
	return err
}

type cutError struct {
	text string
	err  error
}

func (e cutError) Error() string { return e.text }
func (e cutError) Unwrap() error { return e.err }
