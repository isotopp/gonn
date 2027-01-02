package headerfile_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/headerfile"
)

func TestFold(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, text, want string }{
		{"nothing", "", ""},
		{"case", "Re: HELM", "re: helm"},
		{"accents", "Grüße aus dem CAFÉ", "grusse aus dem cafe"},
		{"accents as marks of their own", "Gru\u0308ße, Cafe\u0301", "grusse, cafe"},
		{"many marks", "z" + strings.Repeat("\u0301", 100) + "a", "za"},
		{"capital sharp s", "GROẞ", "gross"},
		{"letters with a stroke", "Øre Łódź Đorđe Ħamrun", "ore lodz dorde hamrun"},
		{"ligatures", "Œuvre Ærø ﬁn", "oeuvre aero fin"},
		{"Icelandic", "Þórður", "thordur"},
		{"Turkish i", "İstanbul ılık", "istanbul ilik"},
		{"Greek, with a sigma at the end", "ΟΔΥΣΣΕΎΣ Οδυσσεύς", "οδυσσευσ οδυσσευσ"},
		{"Cyrillic", "Ёлка Чайка", "елка чаика"},
		{"full width", "ＡＢＣ１２", "abc12"},
		{"Japanese keeps its voiced sounds", "がハｶﾞ", "がハガ"},
		{"Chinese", "新聞組", "新聞組"},
		{"Korean", "한국어", "한국어"},
		{"Thai keeps its vowels", "กิน", "กิน"},
		{"what is not seen", "Fahr\u00adrad\u200bhelm\ufeff ❤\ufe0f", "fahrradhelm ❤"},
		{"blanks and controls", " a\t\r\n b\u00a0\x00c\x01\x7f\u2028 ", "a b c"},
		{"invalid bytes", "gr\xfc\xdfe", "gr\ufffde"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := headerfile.Fold(test.text, 1000); got != test.want {
				t.Errorf("Fold(%q) = %q; want %q", test.text, got, test.want)
			}
		})
	}
}

func TestFoldKeepsALimit(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		text  string
		limit int
		want  string
	}{
		{"abcdef", 6, "abcdef"},
		{"abcdef", 5, "abcde"},
		{"abcd efg", 5, "abcd"},
		{"ab新聞", 7, "ab新"},
		{"ab新聞", 8, "ab新聞"},
		{"\u0301" + strings.Repeat("ﷺ", 1<<20), 10, "صلى ا"},
		{strings.Repeat("\u0301", 1<<20) + "a", 10, ""},
	} {
		if got := headerfile.Fold(test.text, test.limit); got != test.want {
			t.Errorf("Fold(%.20q, %d) = %q; want %q", test.text, test.limit, got, test.want)
		}
	}
}

// The separators of a block's columns must not come from a text, and what a
// user copies from a folded text must find it again.
func FuzzFold(f *testing.F) {
	for _, text := range []string{"Grüße\x00\x01", "e\u0301\u0323 が 한국어 ﷺ", "\xff\u200d İ ǅ", "\xf7ó", "ᾳͅ Ꮳ ꭰ"} {
		f.Add(text)
	}
	f.Fuzz(func(t *testing.T, text string) {
		got := headerfile.Fold(text, 100)
		if len(got) > 100 || !utf8.ValidString(got) {
			t.Errorf("Fold(%q) = %q, %d bytes", text, got, len(got))
		}
		if i := strings.IndexFunc(got, func(r rune) bool { return r < ' ' }); i >= 0 {
			t.Errorf("Fold(%q) = %q has a control character", text, got)
		}
		if again := headerfile.Fold(got, 100); again != got {
			t.Errorf("Fold(%q) = %q, and folded again %q", text, got, again)
		}
	})
}

func BenchmarkFold(b *testing.B) {
	for _, text := range []string{"Re: Looking for a replacement power supply, 12 V (4711)", "Re: Änderungen am Fahrplan im nächsten Jahr (4711)"} {
		b.Run(text[:6], func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				headerfile.Fold(text, 1000)
			}
		})
	}
}
