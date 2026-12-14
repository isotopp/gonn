package outbound

import (
	"bytes"
	"testing"
)

func TestForwardedArticleTrace(t *testing.T) {
	body := "Some MIME body bytes.\r\n.Path: stays in the body\r\nXref: stays in the body\r\n"
	preserved := "Subject: one\r\n\t folded bit\r\nContent-Type: text/plain; charset=UTF-8\r\n" +
		"Distribution: local\r\nCancel-Lock: sha256:fixture\r\n"
	original := "pAtH:\tupstream!\r\n source!not-for-mail\r\n" +
		"xReF: old.site group:1\r\n\t other:2\r\n" + preserved + "\r\n" + body
	// The stored Path is sent as it is: admission added this site to it
	// (RFC 5537 section 3.2.1).
	want := "pAtH:\tupstream!\r\n source!not-for-mail\r\n" + preserved + "\r\n" + body
	encoded, err := outboundArticleBytes([]byte(original))
	if err != nil || !bytes.Equal(encoded, []byte(want)) {
		t.Fatalf("outbound article = %q, %v; want %q", encoded, err, want)
	}

	// An article stored before gonn refused the obsolete blank before the
	// colon is not forwarded: downstream servers may read the field as Path
	// or Xref, which relay cannot rewrite or strip reliably.
	for _, field := range []string{"Xref : old.site group:1\r\n", "X-Note\t: v\r\n"} {
		original = "Path: upstream!not-for-mail\r\n" + field + preserved + "\r\n" + body
		if encoded, err := outboundArticleBytes([]byte(original)); err == nil {
			t.Errorf("outbound article = %q; want an error for %q", encoded, field)
		}
	}
}
