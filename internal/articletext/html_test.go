package articletext_test

import (
	"reflect"
	"testing"

	"gonn/internal/articletext"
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
