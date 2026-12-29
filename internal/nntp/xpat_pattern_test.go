package nntp

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// The patterns of XPAT (RFC 2980 §2.9), as INN's uwildmat_simple takes
// them.
func TestXPATPattern(t *testing.T) {
	for _, test := range []struct {
		pattern   string
		matches   []string
		unmatched []string
	}{
		{"foo", []string{"foo"}, []string{"", "Foo", "foobar", "a foo"}},
		{"*", []string{"", "x"}, nil},
		{"**o**", []string{"o", "foo", "oxx"}, []string{"", "x"}},
		{"foo*", []string{"foo", "foobar"}, []string{"a foo", "fo"}},
		{"*foo", []string{"foo", "foofoo", "fofoo"}, []string{"foo ", "food"}},
		{"*foo*bar*", []string{"foobar", "a foo b bar c", "foofoobar"}, []string{"barfoo", "foobr"}},
		{"a*b*c", []string{"abc", "abcbc"}, []string{"abcb", "bc"}},
		{"f?o", []string{"foo", "f?o", "füo", "f€o"}, []string{"fo", "fooo"}},
		// A byte that is not UTF-8 is one character.
		{"f?o", []string{"f\xfco"}, []string{"f\xfc\xfco"}},
		{"grüße", []string{"grüße", "gr\xfc\xdfe"}, []string{"GRÜSSE"}},
		// Thunderbird spells both cases of each letter out.
		{"*[Ff][Oo][Oo]*", []string{"foo", "a FOO b", "seafOOd"}, []string{"fo o", "FO"}},
		{"*[Üü][Bb][Ee][Rr]*", []string{"Über", "darüber hinaus"}, []string{"uber"}},
		{"[a-c]", []string{"a", "b", "c"}, []string{"d", "-", "ab", ""}},
		{"[a-ceg-h]", []string{"b", "e", "h"}, []string{"d", "f"}},
		{"[α-ω]", []string{"λ"}, []string{"Λ", "l"}},
		{"[^a-c]", []string{"d", "^", "ü"}, []string{"a", "", "dd"}},
		{"[]a]", []string{"]", "a"}, []string{"[", "b"}},
		{"[^]a]", []string{"b"}, []string{"]", "a"}},
		{"[a^]", []string{"a", "^"}, []string{"b"}},
		{"[-a]", []string{"-", "a"}, []string{"b"}},
		{"[a-]", []string{"-", "a"}, []string{"b"}},
		// The second hyphen cannot begin another range.
		{"[a-e-n]", []string{"c", "-", "n"}, []string{"g"}},
		{"[m-a]", []string{"m"}, []string{"a", "c"}},
		// A backslash means nothing special in a set.
		{`[\]`, []string{`\`}, []string{"]", ""}},
		{`[*?]`, []string{"*", "?"}, []string{"x"}},
		{`\*\?\[\\`, []string{`*?[\`}, []string{`xx[\`}},
		{`\foo`, []string{"foo"}, []string{`\foo`}},
		{"]", []string{"]"}, nil},
		// There are no lists and no negation.
		{"!foo", []string{"!foo"}, []string{"bar"}},
		{"foo,bar", []string{"foo,bar"}, []string{"foo", "bar"}},
		{"@foo", []string{"@foo"}, []string{"foo"}},
		// What is not finished matches nothing.
		{"foo[", nil, []string{"foo", "foo["}},
		{"*[a", nil, []string{"a", "[a"}},
		{"[]", nil, []string{"", "]", "[]"}},
		{"[^]", nil, []string{"", "^", "a"}},
		{`foo\`, nil, []string{"foo", `foo\`}},
	} {
		pattern := parseXPATPattern(test.pattern)
		for _, text := range test.matches {
			if !pattern.match(t.Context(), text) {
				t.Errorf("%q does not match %q", test.pattern, text)
			}
		}
		for _, text := range test.unmatched {
			if pattern.match(t.Context(), text) {
				t.Errorf("%q matches %q", test.pattern, text)
			}
		}
	}
}

// Many stars do not make the matcher try every way to divide a text: here
// there are more ways than could ever be tried.
func TestXPATPatternIsNotExponential(t *testing.T) {
	text := strings.Repeat("a", 10_000)
	done := make(chan bool, 1)
	go func() { done <- parseXPATPattern(strings.Repeat("*a", 200)+"*b").match(t.Context(), text) }()
	select {
	case matched := <-done:
		if matched {
			t.Fatal("a text without b matches")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the matcher takes too long")
	}
}

// FuzzXPATPattern compares the matcher with a plain recursive one, which
// is written after INN's.
func FuzzXPATPattern(f *testing.F) {
	for _, seed := range [][2]string{
		{"*[Ff][Oo][Oo]*", "a FOO"}, {"*a*a*b", "aaab"}, {"[^a-c]?*", "düx"}, {`\[[]x]*\`, "[]"}, {"[a-c-e]", "-"}, {"*ü", "x\xfc"}, {"[", "["},
	} {
		f.Add(seed[0], seed[1])
	}
	f.Fuzz(func(t *testing.T, pattern, text string) {
		got := parseXPATPattern(pattern).match(t.Context(), text)
		// The recursive one takes too long for more, and knows only UTF-8.
		if len(pattern) > 12 || len(text) > 12 || !utf8.ValidString(pattern) || !utf8.ValidString(text) {
			return
		}
		if want := matchRecursively([]rune(pattern), []rune(text)); got != want {
			t.Fatalf("%q matches %q: %v, want %v", pattern, text, got, want)
		}
	})
}

func matchRecursively(pattern, text []rune) bool {
	if len(pattern) == 0 {
		return len(text) == 0
	}
	if pattern[0] == '*' {
		return matchRecursively(pattern[1:], text) || len(text) > 0 && matchRecursively(pattern, text[1:])
	}
	if len(text) == 0 {
		return false
	}
	switch pattern[0] {
	case '?':
		return matchRecursively(pattern[1:], text[1:])
	case '\\':
		return len(pattern) > 1 && pattern[1] == text[0] && matchRecursively(pattern[2:], text[1:])
	case '[':
		first := 1
		if len(pattern) > 1 && pattern[1] == '^' {
			first = 2
		}
		end := first + 1
		for end < len(pattern) && pattern[end] != ']' {
			end++
		}
		if end >= len(pattern) {
			return false
		}
		in, mayRange := false, false
		for i := first; i < end; i++ {
			if mayRange && pattern[i] == '-' && i+1 < end {
				in = in || pattern[i-1] <= text[0] && text[0] <= pattern[i+1]
				i++
				mayRange = false
				continue
			}
			in, mayRange = in || pattern[i] == text[0], true
		}
		return in == (first == 1) && matchRecursively(pattern[end+1:], text[1:])
	}
	return pattern[0] == text[0] && matchRecursively(pattern[1:], text[1:])
}
