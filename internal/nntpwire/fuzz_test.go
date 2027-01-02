package nntpwire_test

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/textproto"
	"testing"

	"github.com/isotopp/gonn/internal/nntpwire"
)

// FuzzReadArticle checks that an accepted article has only whole lines, and is the
// same when it is written and read again; that the size of the buffer changes
// nothing; and that what follows the final dot is left for the next command. A
// block that was read whole and has a clear end stops at the first lone dot
// between CRLFs, accepted or not.
func FuzzReadArticle(f *testing.F) {
	f.Add([]byte("Path: a\r\n\r\n..x\r\n.\r\nQUIT\r\n"))
	f.Add([]byte("a\nb\r\n.\r\n"))
	f.Add([]byte("a\r\n.\n.\r\n.x\r\n.\r\n"))
	f.Add([]byte("a\r\r\n.\r\n"))
	f.Add([]byte("a\x00\r\n.\r\n"))
	f.Add(append(bytes.Repeat([]byte("x"), 40), "\r\n.\r\n"...))
	f.Add([]byte("a\n.\r\nQUIT\r\n"))
	f.Add(append([]byte("A: b\r\n\r\n"), append(bytes.Repeat([]byte("x"), 300), "\r\n.\r\n"...)...))
	const limit = 256
	f.Fuzz(func(t *testing.T, stream []byte) {
		small := bufio.NewReaderSize(bytes.NewReader(stream), 16)
		large := bufio.NewReaderSize(bytes.NewReader(stream), 4096)
		got, err := nntpwire.ReadArticle(small, limit)
		other, otherErr := nntpwire.ReadArticle(large, limit)
		if fmt.Sprint(err) != fmt.Sprint(otherErr) || !bytes.Equal(got, other) {
			t.Fatalf("a buffer of 16 gives %q, %v; one of 4096 %q, %v", got, err, other, otherErr)
		}
		rest, _ := io.ReadAll(small)
		read := append([]byte("\r\n"), stream[:len(stream)-len(rest)]...) // The command before ends with CRLF.
		dot := []byte("\r\n.\r\n")
		switch {
		case errors.Is(err, nntpwire.ErrArticleEnd):
			if bytes.Contains(read, dot) || !bytes.HasSuffix(read, []byte("\n.\r\n")) {
				t.Errorf("%v after %q", err, read)
			}
		case err == nil || errors.Is(err, nntpwire.ErrArticleTooLarge) || errors.Is(err, nntpwire.ErrArticleFraming):
			if bytes.Index(read, dot) != len(read)-len(dot) {
				t.Errorf("%v after %q", err, read)
			}
		}
		if err != nil {
			if got != nil {
				t.Errorf("%q with %v", got, err)
			}
			if tooLarge, ok := errors.AsType[*nntpwire.TooLargeError](err); ok {
				otherLarge, _ := errors.AsType[*nntpwire.TooLargeError](otherErr)
				header := tooLarge.Header
				if !bytes.Equal(header, otherLarge.Header) || len(header) > limit ||
					len(header) > 0 && bytes.Index(header, []byte("\r\n\r\n")) != len(header)-4 {
					t.Errorf("headers %q and %q", header, otherLarge.Header)
				}
			}
			return
		}
		if len(got) > limit || bytes.Count(got, []byte("\r")) != bytes.Count(got, []byte("\r\n")) ||
			bytes.Count(got, []byte("\n")) != bytes.Count(got, []byte("\r\n")) || bytes.IndexByte(got, 0) >= 0 ||
			len(got) > 0 && !bytes.HasSuffix(got, []byte("\r\n")) {
			t.Errorf("accepted %q", got)
		}
		var wire bytes.Buffer
		writer := textproto.NewWriter(bufio.NewWriter(&wire)).DotWriter()
		_, _ = writer.Write(got)
		_ = writer.Close()
		if len(got) > 0 && !bytes.Equal(append(wire.Bytes(), rest...), stream) {
			t.Errorf("read %q and %q from %q", got, rest, stream)
		}
	})
}
