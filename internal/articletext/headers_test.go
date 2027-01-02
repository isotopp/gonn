package articletext_test

import (
	"reflect"
	"testing"

	"github.com/isotopp/gonn/internal/articletext"
)

func TestHeaderValues(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, field, want string
	}{
		// The separation rules of RFC 2047 section 8, in a comment and in text.
		{"one word in a comment", "Subject: (=?ISO-8859-1?Q?a?=)", "(a)"},
		{"a blank before ordinary text stays", "Subject: (=?ISO-8859-1?Q?a?= b)", "(a b)"},
		{"blanks between words go", "Subject: =?ISO-8859-1?Q?a?=  =?ISO-8859-1?Q?b?=", "ab"},
		{"line ends between words go", "Subject: =?ISO-8859-1?Q?a?=\r\n\t=?ISO-8859-1?Q?b?=", "ab"},
		{"an underscore is a blank", "Subject: =?ISO-8859-1?Q?a_b?=", "a b"},
		{"a blank inside the second word", "Subject: =?ISO-8859-1?Q?a?= =?ISO-8859-2?Q?_b?=", "a b"},

		{"base64", "Subject: =?utf-8?B?R3LDvMOfZQ==?= again", "Grüße again"},
		{"names in any case", "Subject: =?UTF-8?q?caf=c3=a9?=", "café"},
		{"a language (RFC 2231 section 5)", "Subject: =?utf-8*de?Q?K=C3=B6ln?=", "Köln"},
		{"a character in two words", "Subject: =?utf-8?Q?K=C3?= =?utf-8?Q?=B6ln?=", "Köln"},
		{"a character set with states", "Subject: =?ISO-2022-JP?B?GyRCRnxLXBsoQg==?=", "日本"},
		{"beside raw 8-bit text", "Subject: Köln =?utf-8?Q?K=C3=B6ln?=", "Köln Köln"},
		{"a blank that does not belong there", "Subject: =?utf-8?Q?a b?=", "a b"},
		{"without blanks around it", "Subject: x=?utf-8?Q?a?=y", "xay"},

		{"an unknown set stays as it is", "Subject: =?x-martian?Q?a?= b", "=?x-martian?Q?a?= b"},
		{"an unknown encoding stays as it is", "Subject: =?utf-8?X?a?= b", "=?utf-8?X?a?= b"},
		{"an unfinished word stays as it is", "Subject: =?utf-8?Q?abc", "=?utf-8?Q?abc"},
		{"a decoded word is not decoded again", "Subject: =?utf-8?Q?=3D=3Futf-8=3FQ=3Fa=3F=3D?=", "=?utf-8?Q?a?="},
		{"fields for programs are not decoded", "Newsgroups: =?utf-8?Q?a?=", "=?utf-8?Q?a?="},

		{"a name", "From: =?iso-8859-1?Q?J=F6rg_Beispiel?= <j@news.example>", "Jörg Beispiel <j@news.example>"},
		{"a name with a comma is quoted", "From: =?utf-8?Q?Muster=2C_J=C3=B6rg?= <j@news.example>",
			`"Muster, Jörg" <j@news.example>`},
		{"a name cannot pose as an address", "From: =?utf-8?Q?Boss_=3Cboss=40big.example=3E?= <j@news.example>",
			`"Boss <boss@big.example>" <j@news.example>`},
		{"a name in quotation marks", `From: "=?utf-8?Q?J=C3=B6rg_=22J=22?=" <j@news.example>`,
			`"Jörg \"J\"" <j@news.example>`},
		{"a name in a comment", "From: j@news.example (=?utf-8?Q?J=C3=B6rg_=28x?=)", `j@news.example (Jörg \(x)`},

		{"control characters go", "Subject: a\x00b\x1b[31mc", "ab[31mc"},
		{"a decoded line end is a blank", "Subject: =?utf-8?Q?a=0D=0AX-Evil:_b?=", "a X-Evil: b"},
		{"a tab is a blank", "Subject: a\tb", "a b"},
		{"folded", "Subject: one\r\n two\r\n\tthree", "one two three"},
	} {
		t.Run(test.name, func(t *testing.T) {
			headers := articletext.Decode([]byte(test.field+"\r\n"), "").Headers
			if len(headers) != 1 || headers[0].Value != test.want {
				t.Errorf("Decode(%q) has the headers %+v, want the value %q", test.field, headers, test.want)
			}
		})
	}
}

func TestDirectionIsFlagged(t *testing.T) {
	t.Parallel()
	const override = "‮"
	got := articletext.Decode([]byte("Subject: a"+override+"b\r\nX-Other: שלום\r\n\r\nc"+override+"d\r\n"), "")
	want := articletext.Article{
		Headers: []articletext.Header{
			{Name: "Subject", Value: "a" + override + "b", Bidi: true},
			{Name: "X-Other", Value: "שלום"},
		},
		Parts: []articletext.Part{{Kind: articletext.KindText, Text: "c" + override + "d", Bidi: true}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Decode gives %+v, want %+v", got, want)
	}
}
