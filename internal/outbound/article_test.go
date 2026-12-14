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
	want := "pAtH:\tgonn.example!upstream!\r\n source!not-for-mail\r\n" + preserved + "\r\n" + body
	encoded, err := outboundArticleBytes([]byte(original), "gonn.example")
	if err != nil || !bytes.Equal(encoded, []byte(want)) {
		t.Fatalf("outbound article = %q, %v; want %q", encoded, err, want)
	}

	// The obsolete blank before the colon still names the Path field.
	original = "Path : upstream!not-for-mail\r\nXref : old.site group:1\r\n" + preserved + "\r\n" + body
	want = "Path : gonn.example!upstream!not-for-mail\r\n" + preserved + "\r\n" + body
	encoded, err = outboundArticleBytes([]byte(original), "gonn.example")
	if err != nil || !bytes.Equal(encoded, []byte(want)) {
		t.Fatalf("outbound article = %q, %v; want %q", encoded, err, want)
	}
}
