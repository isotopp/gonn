package article_test

import (
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/article"
)

// RFC 5536 section 3.1.3: "<" dot-atom-text "@" and dot-atom-text or a domain
// literal ">", with at most 250 octets.
func TestValidMessageID(t *testing.T) {
	for id, want := range map[string]bool{
		"<a@b>":           true,
		"<a.b@c.example>": true,
		"<azAZ09!#$%&'*+-/=?^_`{|}~@azAZ09!#$%&'*+-/=?^_`{|}~>": true,
		"<" + strings.Repeat("a", 246) + "@b>":                  true,  // 250 octets
		"<" + strings.Repeat("a", 247) + "@b>":                  false, // 251

		"": false, "<>": false, "<ab>": false, "<@b>": false, "<a@>": false,
		"a@b": false, "xa@b>": false, "<a@bx": false, "<a@b": false, " <a@b>": false, "<a@b> ": false,

		"<.a@b>": false, "<a.@b>": false, "<a..b@c>": false, "<a@.b>": false, "<a@b.>": false, "<a@b..c>": false,
		"<a@b@c>": false, "<a b@c>": false, "<a@b c>": false, "<a\t@b>": false, "<a(b)@c>": false,
		"<\"a\"@b>": false, "<a:b@c>": false, "<a@b[c>": false, "<\u00e9@b>": false, "<a@\u00e9>": false,

		// A domain literal has any printing character but > [ ] and \.
		"<a@[]>": true, "<a@[192.0.2.1]>": true, "<a@[2001:db8::1]>": true, "<a@[!;=?Z^~]>": true,
		"<a@[ b]>": false, "<a@[b\x7f]>": false, "<a@[b>c]>": false, "<a@[b[c]>": false, "<a@[b]c]>": false, "<a@[b\\c]>": false,
		"<a@[b>": false, "<a@b]>": false, "<a@[>": false, "<a@]>": false, "<[a]@b>": false,
	} {
		if got := article.ValidMessageID(id); got != want {
			t.Errorf("ValidMessageID(%q) = %v, want %v", id, got, want)
		}
	}
}

// The name of the site stands in a Message-ID only if it is that of a host: labels
// of at most 63 letters, digits and inner hyphens (RFC 1034 section 3.5, RFC 1123
// section 2.1), more than one of them, and no address.
func TestSiteNamesInAMessageID(t *testing.T) {
	for name, want := range map[string]bool{
		"news.example":                       true,
		"azAZ09.example":                     true,
		"9-a.example":                        true,
		"news.1x":                            true,
		"news.x1":                            true,
		"xn--bcher-kva.example":              true,
		strings.Repeat("a", 63) + ".example": true,
		strings.Repeat("a", 64) + ".example": false,

		"": false, "news": false, ".example": false, "news.": false, "news..example": false,
		"-a.example": false, "a-.example": false, "a_b.example": false, "a b.example": false, "a/b.example": false,
		"a:b.example": false, "a@b.example": false, "a[b.example": false, "a`b.example": false, "a{b.example": false,
		"news.1": false, "192.0.2.1": false,
	} {
		id, err := article.SiteMessageID("x", name)
		if want && (err != nil || id != "<x@"+name+">") || !want && err == nil {
			t.Errorf("SiteMessageID for %q = %q, %v; want it to be good: %v", name, id, err, want)
		}
	}
	// 250 octets are the limit here too.
	for length, want := range map[int]bool{235: true, 236: false} {
		if _, err := article.SiteMessageID(strings.Repeat("a", length), "news.example"); (err == nil) != want {
			t.Errorf("SiteMessageID with %d octets before the @: %v; want it to be good: %v", length, err, want)
		}
	}
}
