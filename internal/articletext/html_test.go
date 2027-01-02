package articletext_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/articletext"
)

func TestHTML(t *testing.T) {
	t.Parallel()
	text := func(text string) articletext.Part {
		return articletext.Part{Kind: articletext.KindText, Text: text}
	}
	quote := func(level int, text string) articletext.Part {
		return articletext.Part{Kind: articletext.KindQuote, Level: level, Text: text}
	}
	for _, test := range []struct {
		name, html string
		want       []articletext.Part
	}{
		{"paragraphs and lines", "<P>One\r\n two<br>three</p>\r\n<p>four<div>five</div>six",
			[]articletext.Part{text("One two\nthree\n\nfour\nfive\nsix")}},
		{"empty lines", "a<br><br>b", []articletext.Part{text("a\n\nb")}},
		{"blanks around tags", "a <b> b</b>c<i> </i>d", []articletext.Part{text("a bc d")}},
		{"character references", "&lt;b&gt; &amp;amp; &uuml;&#8364;&#x41;&nbsp;&unknown; &copy", []articletext.Part{text("<b> &amp; ü€A &unknown; ©")}},
		{"references to control characters", "a&#0;b&#8;c&#x1b;d&#10;e&#xD800;", []articletext.Part{text("a�bcd e�")}},
		{"a reference to a direction", "a&#x202E;b", []articletext.Part{{Kind: articletext.KindText, Text: "a‮b", Bidi: true}}},
		{"scripts, styles and titles", "<title>T</title><style>p {}</style>a<SCRIPT>if (a<b) '</p>' </Script >b", []articletext.Part{text("ab")}},
		{"a script without an end", "a<script>alert(1)", []articletext.Part{text("a")}},
		{"a longer name is not the end", "a<script>1</scripts>2</script>b", []articletext.Part{text("ab")}},
		{"comments", "a<!-- <p>x</p> -->b<!-->c<!DOCTYPE html>d<?xml ?>e", []articletext.Part{text("abcde")}},
		{"a comment without an end", "a<!-- b <i>c</i>", []articletext.Part{text("ac")}},
		{"an attribute with a >", `a<img alt="1 > 2" title='<b>' onerror=alert(1)>b`, []articletext.Part{text("ab")}},
		{"an apostrophe in an attribute", "a<p title=it's>b</p>'c", []articletext.Part{text("a\n\nb\n\n'c")}},
		{"a quotation mark without its other", `a<p title="b>c`, []articletext.Part{text("a\n\nc")}},
		{"no tags", "1 < 2 <3 &lt; 4 </ 5>", []articletext.Part{text("1 < 2 <3 < 4")}},
		{"a tag without an end", "a<b", []articletext.Part{text("a")}},
		{"lists", "<ul><li>one<li>two</ul>end", []articletext.Part{text("- one\n- two\n\nend")}},
		{"a table", "<table><tr><td>a<td>b</tr><tr><td>c</table>", []articletext.Part{text("a b\nc")}},
		{"preformatted", "a<pre>\r\n  b  &lt;\r\n\r\n\tc\r\n</pre> d", []articletext.Part{text("a\n\n  b  <\n\n\tc\n\nd")}},
		{"quotations", "a<blockquote type=cite><p>b</p><blockquote>c</blockquote></blockquote>d</blockquote>e",
			[]articletext.Part{text("a"), quote(1, "b"), quote(2, "c"), text("d\n\ne")}},
		{"a > is no quotation", "&gt; a", []articletext.Part{text("> a")}},
	} {
		t.Run(test.name, func(t *testing.T) {
			raw := "Content-Type: text/html; charset=utf-8\r\n\r\n" + test.html + "\r\n"
			if got := articletext.Decode([]byte(raw), "").Parts; !reflect.DeepEqual(got, test.want) {
				t.Errorf("Decode(%q) gives the parts\n%+v, want\n%+v", test.html, got, test.want)
			}
		})
	}
}

// The address of a link follows its label, so that the reader can use it and
// sees where it leads.
func TestLinks(t *testing.T) {
	t.Parallel()
	long := "https://example.org/" + strings.Repeat("x", 1980) // 2000 bytes
	for _, test := range []struct{ name, html, want string }{
		{"after the label", `See <a href="https://example.org/x">here</a>.`, "See here <https://example.org/x>."},
		{"a blank at the end of the label", `<a href="https://example.org/x">here </a>and on`, "here <https://example.org/x> and on"},
		{"every scheme", `<a href=http://a.example/>1</a> <a href='MailTo:ada@news.example'>2</a> <a href=news:example.test>3</a>`,
			"1 <http://a.example/> 2 <mailto:ada@news.example> 3 <news:example.test>"},
		{"among other attributes", `<A Class=x HREF = "https://example.org/x" title="href=">a</A>`, "a <https://example.org/x>"},
		{"the first of two", `<a href=https://one.example href=https://two.example>a</a>`, "a <https://one.example>"},
		{"another attribute", `<a data-href=https://example.org title="a href=https://example.org">a</a>`, "a"},
		{"an equals sign in a word", `<a href=https://example.org/?a="b>c</a>`, `c <https://example.org/?a="b>`},
		{"a label with elements", `<a href=https://example.org/x><b>a</b> <i>b</i></a>`, "a b <https://example.org/x>"},
		{"no label", `<a href=https://example.org/x><img src=y></a>`, "<https://example.org/x>"},

		{"the label is the address", `<a href="https://example.org/x">https://example.org/x</a>`, "https://example.org/x"},
		{"no scheme, no slash, the host in capitals", `<a href="https://example.org/"> Example.ORG </a>`, "Example.ORG"},
		{"a slash only in the label", `<a href="https://example.org/x">https://example.org/x/</a>`, "https://example.org/x/"},
		{"a mail address", `<a href="mailto:ada@news.example">ada@News.example</a>`, "ada@News.example"},
		{"the path in capitals", `<a href="https://example.org/x">example.org/X</a>`, "example.org/X <https://example.org/x>"},
		{"another scheme", `<a href="http://example.org">https://example.org</a>`, "https://example.org <http://example.org>"},
		{"another host", `<a href="https://evil.example/">https://bank.example/</a>`, "https://bank.example/ <https://evil.example/>"},
		{"a label on two lines", `<a href="https://example.org">exam<br>ple.org</a>`, "exam\nple.org <https://example.org>"},

		{"other schemes", `<a href="javascript:alert(1)">a</a> <a href="data:text/html,x">b</a> <a href="file:///etc">c</a>`, "a b c"},
		{"hidden schemes", `<a href="java&#115;cript:alert(1)">a</a> <a href=" &#1;java&#10;script:alert(1)">b</a>`, "a b"},
		{"relative addresses", `<a href="/x">a</a> <a href="//example.org">b</a> <a href="#c">c</a> <a href="https:x">d</a>`, "a b c d"},
		{"nothing behind the scheme", `<a href="https://">a</a> <a href="mailto:">b</a> <a href>c</a> <a href=>d</a>`, "a b c d"},

		{"references", `<a href="&#104;ttps://example.org/?a=1&amp;b=2&#x26;c=3">a</a>`, "a <https://example.org/?a=1&b=2&c=3>"},
		{"what only looks like a reference", `<a href="https://example.org/?a=1&copy=2&region=3&copyx;">a</a>`,
			"a <https://example.org/?a=1&copy=2&region=3&copyx;>"},
		{"a faked end", `<a href="https://example.org/&gt; <https://bank.example/">a</a>`,
			"a <https://example.org/%3E%20%3Chttps://bank.example/>"},
		// A browser takes line ends and tabs out of an address.
		{"a faked line", `<a href="https://example.org/&#10;a&#13;b&#9;c&#0;d&#x2028;e&nbsp;f">a</a>`,
			"a <https://example.org/abc\uFFFDd%E2%80%A8e%C2%A0f>"},
		{"a changed direction", `<a href="https://example.org/&#x202E;a">a</a>`, "a <https://example.org/%E2%80%AEa>"},
		{"other letters", `<a href="https://example.org/K&ouml;ln">a</a>`, "a <https://example.org/Köln>"},

		{"as long as allowed", `<a href="` + long + `">a</a>`, "a <" + long + ">"},
		{"too long", `<a href="` + long + `x">a</a>`, "a"},

		{"not closed", `<a href=https://example.org/x>a<p>b`, "a\n\nb <https://example.org/x>"},
		{"one in the other", `<a href=https://one.example>a<a href=https://two.example>b</a>c</a>d`,
			"a <https://one.example>b <https://two.example>cd"},
		{"a tag without an end", `a<a href=https://example.org/x`, "a"},
		{"closed only", `a</a>b`, "ab"},
		{"a quotation mark without its other", `<a href="https://example.org/x>a</a>`, "a"},
	} {
		t.Run(test.name, func(t *testing.T) {
			raw := "Content-Type: text/html; charset=utf-8\r\n\r\n" + test.html + "\r\n"
			want := []articletext.Part{{Kind: articletext.KindText, Text: test.want}}
			if got := articletext.Decode([]byte(raw), "").Parts; !reflect.DeepEqual(got, want) {
				t.Errorf("Decode(%q) gives the parts\n%+v, want\n%+v", test.html, got, want)
			}
		})
	}
}
