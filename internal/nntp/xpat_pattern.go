package nntp

import (
	"context"
	"strings"
	"unicode/utf8"
)

// xpatPattern is a pattern of XPAT (RFC 2980 §2.9), which INN matches with
// uwildmat_simple: * stands for any text, ? for one character, [...] for
// one of a set and [^...] for one that is not in it, and a backslash takes
// the special meaning from the next character. Unlike the wildmats that
// select groups, it has no lists with commas and no "!". It matches a whole
// value, and minds the case.
//
// A character is one of UTF-8. A byte that is not part of one counts as the
// character with its number, as in ISO 8859-1.
type xpatPattern []xpatElement

// xpatElement is a star, or matches one character: one in ranges, or with
// except set one that is not.
type xpatElement struct {
	star   bool
	except bool
	ranges []xpatRange
}

type xpatRange struct{ first, last rune }

// parseXPATPattern reads a pattern. As in INN, one with a set that does not
// end, or with a backslash at its end, is no error but matches nothing.
func parseXPATPattern(value string) xpatPattern {
	var pattern xpatPattern
	for value != "" {
		char, size := nextCharacter(value)
		value = value[size:]
		switch char {
		case '*':
			pattern = append(pattern, xpatElement{star: true})
			continue
		case '?':
			pattern = append(pattern, xpatElement{except: true})
			continue
		case '[':
			element, rest, ok := parseXPATSet(value)
			if !ok {
				return append(pattern, xpatElement{}) // No character is in it.
			}
			pattern, value = append(pattern, element), rest
			continue
		case '\\':
			if value == "" {
				return append(pattern, xpatElement{})
			}
			char, size = nextCharacter(value)
			value = value[size:]
		}
		pattern = append(pattern, xpatElement{ranges: []xpatRange{{char, char}}})
	}
	return pattern
}

// parseXPATSet reads a set after its opening bracket, and returns what
// follows the closing one. A closing bracket in the first place belongs to
// the set, and a hyphen that is not between two characters stands for
// itself.
func parseXPATSet(value string) (element xpatElement, rest string, ok bool) {
	value, element.except = strings.CutPrefix(value, "^")
	if value == "" {
		return element, "", false
	}
	end := strings.IndexByte(value[1:], ']') + 1
	if end == 0 {
		return element, "", false
	}
	members, rest := value[:end], value[end+1:]
	mayRange := false // Whether a hyphen makes a range with the last character.
	for members != "" {
		if mayRange && members[0] == '-' && len(members) > 1 {
			last, size := nextCharacter(members[1:])
			// The first character stays in the set also when last is lower.
			first := element.ranges[len(element.ranges)-1].first
			element.ranges = append(element.ranges, xpatRange{first, last})
			members, mayRange = members[1+size:], false
			continue
		}
		char, size := nextCharacter(members)
		element.ranges = append(element.ranges, xpatRange{char, char})
		members, mayRange = members[size:], true
	}
	return element, rest, true
}

// nextCharacter returns the character that a text starts with, and its
// length in bytes.
func nextCharacter(text string) (rune, int) {
	char, size := utf8.DecodeRuneInString(text)
	if char == utf8.RuneError && size == 1 {
		char = rune(text[0])
	}
	return char, size
}

// match reports whether the whole text matches. When a character does not
// fit, it goes back to the last star only: an earlier one could not find
// anything more. So the time is at most the length of the text times that
// of the pattern, whatever the pattern is. It is false too when ctx ends first.
func (p xpatPattern) match(ctx context.Context, text string) bool {
	const lookEvery = 1024 // Times that it goes back.
	back := 0
	at, next := 0, 0      // In the text and in the pattern.
	star, resume := -1, 0 // The last star, and where the text after it began.
	for at < len(text) {
		if next < len(p) && p[next].star {
			star, resume = next, at
			next++
			continue
		}
		char, size := nextCharacter(text[at:])
		if next < len(p) && p[next].matches(char) {
			at += size
			next++
			continue
		}
		if star < 0 {
			return false
		}
		if back++; back%lookEvery == 0 && ctx.Err() != nil {
			return false
		}
		// The star takes one more character.
		_, size = nextCharacter(text[resume:])
		resume += size
		at, next = resume, star+1
	}
	for next < len(p) && p[next].star {
		next++
	}
	return next == len(p)
}

func (e xpatElement) matches(char rune) bool {
	for _, r := range e.ranges {
		if r.first <= char && char <= r.last {
			return !e.except
		}
	}
	return e.except
}
