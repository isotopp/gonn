package spamrules

import (
	"errors"
	"regexp/syntax"
	"strings"
	"time"
)

// Problem is what is wrong with one part of a rule.
type Problem struct {
	// Part is the key of the part in the file, such as pattern.
	Part string
	Text string
	// Start and End are where in the pattern the error is, in bytes. Both are 0 if it
	// has no place there.
	Start, End int
}

// Checked is what gonn says of a rule before it is saved.
type Checked struct {
	// Problems has all parts that are wrong. Without one, the rule can be saved, unless
	// there are too many rules.
	Problems []Problem
	// Over and OnEveryArticle are as in Rules.
	Over, OnEveryArticle bool
}

// Check looks at each part of a rule. Unlike Parse, it does not stop at the first that
// is wrong, and says where in the pattern an error is.
func Check(entry Rule, now time.Time) Checked {
	compiled := &rule{Rule: entry}
	var checked Checked
	for _, part := range parts {
		err := part.check(compiled)
		if err == nil {
			continue
		}
		problem := Problem{Part: part.name, Text: err.Error()}
		if part.name == "pattern" {
			problem.Start, problem.End = placeOf(entry.Pattern)
		}
		checked.Problems = append(checked.Problems, problem)
	}
	checked.Over = compiled.over(now)
	checked.OnEveryArticle = compiled.pattern != nil && compiled.literals == nil
	return checked
}

// placeOf returns where in a pattern the error of its syntax is, or zeros if it has none,
// or one that has no single place. The parser names the wrong part only by its text,
// which can be in the pattern more than once.
func placeOf(pattern string) (start, end int) {
	parse := func(pattern string) (invalid syntax.Error) {
		_, err := syntax.Parse(flags+pattern, syntax.Perl)
		if found, ok := errors.AsType[*syntax.Error](err); ok {
			return *found
		}
		return invalid
	}
	invalid := parse(pattern)
	if invalid.Code == "" {
		return 0, 0
	}
	switch invalid.Code {
	case syntax.ErrMissingParen, syntax.ErrUnexpectedParen:
		at := unpaired(pattern)
		return at, at + 1
	case syntax.ErrTrailingBackslash:
		return len(pattern) - 1, len(pattern)
	case syntax.ErrLarge, syntax.ErrNestingDepth:
		return 0, 0
	}
	// The parser goes from left to right, and stops at the first error. So the wrong part
	// is the last one with this text before which the pattern does not have the error. If
	// others with this text overlap it, as in (?(?(, it is the first of them.
	size := len(invalid.Expr)
	found := -1
	for at := len(pattern) - size; at >= 0 && (found < 0 || at > found-size); at-- {
		if strings.HasPrefix(pattern[at:], invalid.Expr) && parse(pattern[:at]) != invalid && parse(pattern[:at+size]) == invalid {
			found = at
		}
	}
	if found < 0 {
		return 0, 0
	}
	return found, found + size
}

// unpaired returns the place of the first ) without a (, or else of the last ( without
// a ), in a pattern that has one.
func unpaired(pattern string) int {
	var open []int
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '\\':
			if i++; i < len(pattern) && pattern[i] == 'Q' {
				end := strings.Index(pattern[i:], `\E`)
				if end < 0 {
					end = len(pattern)
				}
				i += end + 1
			}
		case '[':
			i = classEnd(pattern, i)
		case '(':
			open = append(open, i)
		case ')':
			if len(open) == 0 {
				return i
			}
			open = open[:len(open)-1]
		}
	}
	if len(open) == 0 {
		return 0
	}
	return open[len(open)-1]
}

// classEnd returns the place of the ] that ends the character class which begins at start.
func classEnd(pattern string, start int) int {
	i := start + 1
	if i < len(pattern) && pattern[i] == '^' {
		i++
	}
	for first := i; i < len(pattern); i++ {
		switch {
		case pattern[i] == '\\':
			i++
		case pattern[i] == ']' && i > first:
			return i
		case strings.HasPrefix(pattern[i:], "[:"):
			if end := strings.Index(pattern[i+2:], ":]"); end >= 0 {
				i += end + 3
			}
		}
	}
	return i
}

// Explained is why a rule alone fits an article, or does not.
type Explained struct {
	// InGroups is false if the rule is not for the groups that the article names.
	InGroups bool
	// Text is the field that the rule looks at. It is empty if the article has none.
	Text []byte
	// Start and End are the first part of Text that fits, in bytes, and Found is false if
	// none does. Both are the same for a pattern that fits a place, such as \b.
	Start, End int
	Found      bool
}

// Explain looks at an article with the first of these rules, as Alone returns it. It
// takes a time that grows with the text and the pattern only, as Search does.
func (r Rules) Explain(article Article) Explained {
	rule := r.rules[0]
	isFor := scoping{article: article, scopes: r.scopes, left: maxGroupWork}
	explained := Explained{InGroups: isFor.rule(rule), Text: article.Text(rule.Field)}
	if len(explained.Text) > 0 { // No rule fits an empty text.
		if at := rule.pattern.FindIndex(explained.Text); at != nil {
			explained.Start, explained.End, explained.Found = at[0], at[1], true
		}
	}
	return explained
}
