package threads

import (
	"strings"
	"unicode"
)

// BaseSubject returns a decoded subject without the marks of replies,
// forwards and mailing lists, as RFC 5256 section 2.1 defines it, plus the
// German reply prefix "Aw:". Its letters keep their case; use SubjectKey to
// compare subjects.
func BaseSubject(subject string) string {
	base, _ := parseSubject(subject)
	return base
}

// SubjectKey returns the base subject in a form that is equal for subjects
// differing only in case. It is for comparing, not for showing. Letters are
// compared as strings.EqualFold does, so "é" as one character and as "e"
// with a combining accent differ.
func SubjectKey(subject string) string {
	return foldCase(BaseSubject(subject))
}

// foldCase maps each letter to the smallest of its case variants. For an
// ASCII letter that is the capital.
func foldCase(s string) string {
	return strings.Map(func(r rune) rune {
		if r <= unicode.MaxASCII {
			if 'a' <= r && r <= 'z' {
				r -= 'a' - 'A'
			}
			return r
		}
		smallest := r
		for other := unicode.SimpleFold(r); other != r; other = unicode.SimpleFold(other) {
			smallest = min(smallest, other)
		}
		return smallest
	}, s)
}

// parseSubject returns the base subject, and whether what was removed marks
// the article as a reply or forward. The numbers are the steps of the RFC.
func parseSubject(s string) (base string, reply bool) {
	s = collapseSpace(s) // (1)
	for {
		for { // (2)
			s = strings.TrimRight(s, " ")
			rest, found := cutSuffixFold(s, "(fwd)")
			if !found {
				break
			}
			s, reply = rest, true
		}
		for { // (3) to (5)
			s = strings.TrimLeft(s, " ")
			// The blobs are read once, not removed one by one with a new
			// search for a reply prefix behind the others each time.
			last, rest := s, s
			for {
				after, found := cutBlob(rest)
				if !found {
					break
				}
				last, rest = rest, after
			}
			if after, found := cutReplyPrefix(rest); found {
				s, reply = after, true
				continue
			}
			if s = rest; s == "" {
				s = last // A subject of blobs alone keeps the last one.
			}
			break
		}
		inner, found := cutPrefixFold(s, "[fwd:") // (6)
		if !found || !strings.HasSuffix(inner, "]") {
			return s, reply
		}
		s, reply = strings.TrimSuffix(inner, "]"), true
	}
}

// collapseSpace makes one space of each run of white space and line ends.
func collapseSpace(s string) string {
	isSpace := func(r rune) bool { return r == ' ' || r == '\t' || r == '\r' || r == '\n' }
	if !strings.ContainsAny(s, "\t\r\n") && !strings.Contains(s, "  ") {
		return s
	}
	return strings.Join(strings.FieldsFunc(s, isSpace), " ")
}

// cutBlob removes a leading "[text]" and the space behind it.
func cutBlob(s string) (rest string, found bool) {
	if !strings.HasPrefix(s, "[") {
		return s, false
	}
	end := strings.IndexAny(s[1:], "[]")
	if end < 0 || s[1+end] == '[' {
		return s, false
	}
	return strings.TrimLeft(s[end+2:], " "), true
}

// cutReplyPrefix removes a leading "Re:", "Fw:", "Fwd:" or "Aw:", which may
// have a blob before the colon, as in "Re[2]:".
func cutReplyPrefix(s string) (rest string, found bool) {
	for _, word := range []string{"re", "fwd", "fw", "aw"} {
		rest, found := cutPrefixFold(s, word)
		if !found {
			continue
		}
		rest, _ = cutBlob(strings.TrimLeft(rest, " "))
		return strings.CutPrefix(rest, ":")
	}
	return s, false
}

// cutPrefixFold is strings.CutPrefix for an ASCII prefix in any case.
func cutPrefixFold(s, prefix string) (rest string, found bool) {
	if len(s) < len(prefix) || !strings.EqualFold(s[:len(prefix)], prefix) {
		return s, false
	}
	return s[len(prefix):], true
}

// cutSuffixFold is strings.CutSuffix for an ASCII suffix in any case.
func cutSuffixFold(s, suffix string) (rest string, found bool) {
	if len(s) < len(suffix) || !strings.EqualFold(s[len(s)-len(suffix):], suffix) {
		return s, false
	}
	return s[:len(s)-len(suffix)], true
}
