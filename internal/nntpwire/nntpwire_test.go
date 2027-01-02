package nntpwire_test

import (
	"bufio"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/nntpwire"
)

// readArticle reads one data block from input and returns the article, the
// error, and the bytes left unread after it.
func readArticle(t *testing.T, input string, maxBytes, bufferSize int) (string, error, string) {
	t.Helper()
	reader := bufio.NewReaderSize(strings.NewReader(input), bufferSize)
	raw, err := nntpwire.ReadArticle(reader, maxBytes)
	rest, readErr := io.ReadAll(reader)
	if readErr != nil {
		t.Fatalf("read the rest: %v", readErr)
	}
	return string(raw), err, string(rest)
}

func TestReadArticleUnstuffsDots(t *testing.T) {
	raw, err, rest := readArticle(t, "Subject: x\r\n\r\n..hello\r\n...\r\n.\r\nNEXT\r\n", 1<<10, nntpwire.BufferSize)
	if err != nil {
		t.Fatalf("ReadArticle: %v", err)
	}
	if want := "Subject: x\r\n\r\n.hello\r\n..\r\n"; raw != want {
		t.Fatalf("article = %q, want %q", raw, want)
	}
	if rest != "NEXT\r\n" {
		t.Fatalf("rest = %q, want the next command", rest)
	}
}

func TestReadArticleLoneDotEndsArticle(t *testing.T) {
	raw, err, rest := readArticle(t, ".\r\nNEXT\r\n", 1<<10, nntpwire.BufferSize)
	if err != nil || raw != "" {
		t.Fatalf("ReadArticle = %q, %v; want an empty article", raw, err)
	}
	if rest != "NEXT\r\n" {
		t.Fatalf("rest = %q, want the next command", rest)
	}
}

func TestReadArticleTooLargeConsumesToTerminator(t *testing.T) {
	for _, maxBytes := range []int{0, 10} {
		raw, err, rest := readArticle(t, "Subject: too long\r\n\r\nbody\r\n.\r\nNEXT\r\n", maxBytes, nntpwire.BufferSize)
		if !errors.Is(err, nntpwire.ErrArticleTooLarge) {
			t.Fatalf("maxBytes %d: error = %v, want ErrArticleTooLarge", maxBytes, err)
		}
		if raw != "" {
			t.Fatalf("maxBytes %d: article = %q, want none", maxBytes, raw)
		}
		if rest != "NEXT\r\n" {
			t.Fatalf("maxBytes %d: rest = %q, want the next command", maxBytes, rest)
		}
	}
}

// A badly framed article is not the one the peer meant to send, so its
// framing error wins over its size, whichever comes first in the block.
func TestReadArticleTooLargeAndBadlyFramedIsAFramingError(t *testing.T) {
	const long = "0123456789012345678901234567890123456789\r\n"
	for name, input := range map[string]string{
		"framing first":            "Subject: x\n" + long,
		"size first":               long + "Subject: x\nmore\r\n",
		"size first, unstuffed":    long + ".body\r\n",
		"same line":                strings.TrimSuffix(long, "\r\n") + "\nmore\r\n",
		"same line, unstuffed":     "." + long,
		"split CR after the limit": long + "0123456789abcde\rx\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			raw, err, rest := readArticle(t, input+".\r\nNEXT\r\n", 20, 16)
			if !errors.Is(err, nntpwire.ErrArticleFraming) || raw != "" || rest != "NEXT\r\n" {
				t.Fatalf("ReadArticle = %q, %v, rest %q; want ErrArticleFraming and the next command", raw, err, rest)
			}
		})
	}
	raw, err, _ := readArticle(t, long+"..stuffed\r\n0123456789abcde\r\n.\r\n", 20, 16)
	if !errors.Is(err, nntpwire.ErrArticleTooLarge) || raw != "" {
		t.Fatalf("ReadArticle of a well-framed long article = %q, %v; want ErrArticleTooLarge", raw, err)
	}
}

// The final dot belongs to a line of its own, and a bare LF ends no line in NNTP.
// So after one it is not clear whether the article ends at a lone dot, or whether
// what follows still belongs to it.
func TestReadArticleEndAfterABareLFIsUnclear(t *testing.T) {
	const long = "0123456789012345678901234567890123456789"
	for name, input := range map[string]string{
		"line":           "Subject: x\r\n\r\nbody\n",
		"only line":      "\n",
		"dot":            "Subject: x\r\n\r\n.\n",
		"over the limit": "Subject: x\r\n\r\n" + long + "\n",
		"long before":    long + "\r\nbody\n",
		"other fault":    "Sub\rject: x\r\n\r\nbody\n",
		"at the buffer":  "0123456789abcdef\n",
	} {
		t.Run(name, func(t *testing.T) {
			raw, err, rest := readArticle(t, input+".\r\nNEXT\r\n", 30, 16)
			if !errors.Is(err, nntpwire.ErrArticleEnd) || !errors.Is(err, nntpwire.ErrArticleFraming) || raw != "" || rest != "NEXT\r\n" {
				t.Fatalf("ReadArticle = %q, %v, rest %q; want ErrArticleEnd", raw, err, rest)
			}
		})
	}
	for name, input := range map[string]string{
		"bare LF earlier":  "Subject: x\n\r\nbody\r\n",
		"CR at the buffer": "Subject: x\n0123456789abcde\r\n",
		"CR alone":         "Subject: x\n\r\n",
	} {
		_, err, _ := readArticle(t, input+".\r\n", 1<<10, 16)
		if !errors.Is(err, nntpwire.ErrArticleFraming) || errors.Is(err, nntpwire.ErrArticleEnd) {
			t.Errorf("%s: error = %v, want ErrArticleFraming with a clear end", name, err)
		}
	}
}

// The error for an article over the limit has its header, if that was read
// before the limit.
func TestReadArticleTooLargeKeepsTheHeader(t *testing.T) {
	const header = "Subject: x\r\nX: y\r\n\r\n"
	for _, c := range []struct {
		input string
		limit int
		want  string
	}{
		{header + "0123456789012345678901234567890123456789\r\n", 30, header},
		{header + "\r\n\r\n0123456789\r\n", 30, header},
		{header + "body\r\n", len(header), header},
		{header + "body\r\n", len(header) - 1, ""},
		{header + "body\r\n", 0, ""},
		{"X: 0123456789012345678901234567890123456789\r\n" + header, 40, ""},
	} {
		_, err, _ := readArticle(t, c.input+".\r\n", c.limit, 16)
		large, ok := errors.AsType[*nntpwire.TooLargeError](err)
		if !ok || !errors.Is(err, nntpwire.ErrArticleTooLarge) || string(large.Header) != c.want {
			t.Errorf("limit %d: error = %#v, want the header %q", c.limit, err, c.want)
		}
	}
}

func TestReadArticleExactLimitIsAccepted(t *testing.T) {
	raw, err, _ := readArticle(t, "12345678\r\n.\r\n", 10, nntpwire.BufferSize)
	if err != nil || raw != "12345678\r\n" {
		t.Fatalf("ReadArticle = %q, %v; want the article", raw, err)
	}
}

func TestReadArticleFramingErrors(t *testing.T) {
	for name, input := range map[string]string{
		"bare LF":         "Subject: x\n\r\nbody\r\n.\r\nNEXT\r\n",
		"bare CR":         "Subject: x\rmore\r\n\r\nbody\r\n.\r\nNEXT\r\n",
		"NUL":             "Subject: x\x00\r\n\r\nbody\r\n.\r\nNEXT\r\n",
		"unstuffed dot":   "Subject: x\r\n\r\n.body\r\n.\r\nNEXT\r\n",
		"dot without CR":  "Subject: x\r\n\r\n.\nmore\r\n.\r\nNEXT\r\n",
		"split CR then x": "0123456789abcde\rx\r\n.\r\nNEXT\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			raw, err, rest := readArticle(t, input, 1<<10, 16)
			if !errors.Is(err, nntpwire.ErrArticleFraming) {
				t.Fatalf("error = %v, want ErrArticleFraming", err)
			}
			if raw != "" {
				t.Fatalf("article = %q, want none", raw)
			}
			if rest != "NEXT\r\n" {
				t.Fatalf("rest = %q, want the next command", rest)
			}
		})
	}
}

func TestReadArticleLongLinesAcrossBuffer(t *testing.T) {
	// With a 16-byte buffer, the first line breaks between CR and LF, and the
	// second line spans several reads.
	input := "0123456789abcde\r\n" + strings.Repeat("x", 40) + "\r\n.\r\n"
	raw, err, rest := readArticle(t, input, 1<<10, 16)
	if err != nil {
		t.Fatalf("ReadArticle: %v", err)
	}
	if want := strings.TrimSuffix(input, ".\r\n"); raw != want {
		t.Fatalf("article = %q, want %q", raw, want)
	}
	if rest != "" {
		t.Fatalf("rest = %q, want nothing", rest)
	}
}

func TestReadArticleLongLineIsNotATerminator(t *testing.T) {
	// A continued line that ends in ".\r\n" is article text, not the end.
	input := strings.Repeat("x", 16) + ".\r\n.\r\n"
	raw, err, _ := readArticle(t, input, 1<<10, 16)
	if err != nil {
		t.Fatalf("ReadArticle: %v", err)
	}
	if want := strings.TrimSuffix(input, ".\r\n"); raw != want {
		t.Fatalf("article = %q, want %q", raw, want)
	}
}

func TestReadArticleEOFBeforeTerminator(t *testing.T) {
	_, err, _ := readArticle(t, "Subject: x\r\n\r\nbody\r\n", 1<<10, nntpwire.BufferSize)
	if !errors.Is(err, io.EOF) {
		t.Fatalf("error = %v, want io.EOF", err)
	}
}

func TestSplitToken(t *testing.T) {
	for _, tc := range []struct{ value, token, rest string }{
		{"MODE READER", "MODE", "READER"},
		{"LIST\tACTIVE comp.*", "LIST", "ACTIVE comp.*"},
		{"QUIT", "QUIT", ""},
		{"", "", ""},
		{"A  B", "A", " B"},
		{" A", "", "A"},
	} {
		token, rest := nntpwire.SplitToken(tc.value)
		if token != tc.token || rest != tc.rest {
			t.Errorf("SplitToken(%q) = %q, %q; want %q, %q", tc.value, token, rest, tc.token, tc.rest)
		}
	}
}

// The message-id of RFC 3977 section 9.8: "<" 1*248A-NOTGT ">", with
// A-NOTGT = %x21-3D / %x3F-7E.
func TestValidMessageID(t *testing.T) {
	for id, want := range map[string]bool{
		"<x@example.net>":                    true,
		"<x.y>":                              true,
		"<x>":                                true,
		"<!<=?~>":                            true,
		"<" + strings.Repeat("x", 248) + ">": true,
		"<" + strings.Repeat("x", 249) + ">": false,
		"":                                   false,
		"<":                                  false,
		"<>":                                 false,
		"x.y":                                false,
		"<x.y":                               false,
		"x.y>":                               false,
		"<x>y>":                              false,
		"<x y>":                              false,
		"<x\ty>":                             false,
		"<x\x7f>":                            false,
		"<\u00e4>":                           false,
		"<x> <y>":                            false,
	} {
		if got := nntpwire.ValidMessageID(id); got != want {
			t.Errorf("ValidMessageID(%q) = %t, want %t", id, got, want)
		}
	}
}
