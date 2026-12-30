package nntpwire_test

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net/textproto"
	"testing"

	"gonn/internal/nntpwire"
)

// FuzzReadArticle checks that an accepted article has only whole lines, and is the
// same when it is written and read again; that the size of the buffer changes
// nothing; and that what follows the final dot is left for the next command.
func FuzzReadArticle(f *testing.F) {
	f.Add([]byte("Path: a\r\n\r\n..x\r\n.\r\nQUIT\r\n"))
	f.Add([]byte("a\nb\r\n.\r\n"))
	f.Add([]byte("a\r\n.\n.\r\n.x\r\n.\r\n"))
	f.Add([]byte("a\r\r\n.\r\n"))
	f.Add([]byte("a\x00\r\n.\r\n"))
	f.Add(append(bytes.Repeat([]byte("x"), 40), "\r\n.\r\n"...))
	const limit = 256
	f.Fuzz(func(t *testing.T, stream []byte) {
		small := bufio.NewReaderSize(bytes.NewReader(stream), 16)
		large := bufio.NewReaderSize(bytes.NewReader(stream), 4096)
		got, err := nntpwire.ReadArticle(small, limit)
		other, otherErr := nntpwire.ReadArticle(large, limit)
		if !errors.Is(err, otherErr) || !bytes.Equal(got, other) {
			t.Fatalf("a buffer of 16 gives %q, %v; one of 4096 %q, %v", got, err, other, otherErr)
		}
		if err != nil {
			if got != nil {
				t.Errorf("%q with %v", got, err)
			}
			return
		}
		if len(got) > limit || bytes.Count(got, []byte("\r")) != bytes.Count(got, []byte("\r\n")) ||
			bytes.Count(got, []byte("\n")) != bytes.Count(got, []byte("\r\n")) || bytes.IndexByte(got, 0) >= 0 ||
			len(got) > 0 && !bytes.HasSuffix(got, []byte("\r\n")) {
			t.Errorf("accepted %q", got)
		}
		rest, _ := io.ReadAll(small)
		var wire bytes.Buffer
		writer := textproto.NewWriter(bufio.NewWriter(&wire)).DotWriter()
		_, _ = writer.Write(got)
		_ = writer.Close()
		if len(got) > 0 && !bytes.Equal(append(wire.Bytes(), rest...), stream) {
			t.Errorf("read %q and %q from %q", got, rest, stream)
		}
	})
}
