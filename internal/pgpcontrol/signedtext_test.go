package pgpcontrol

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var messages = []string{"big8-newgroup", "big8-newgroup-old-key", "de-newgroup", "de-rmgroup", "de-checkgroups"}

func testdata(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// article returns a real message as gonn keeps it, with CRLF line ends.
func article(t testing.TB, name string) []byte {
	t.Helper()
	return bytes.ReplaceAll(testdata(t, name+".article"), []byte("\n"), []byte("\r\n"))
}

func TestRealMessagesAreRebuilt(t *testing.T) {
	for _, name := range messages {
		sig, text, err := signedMessage(article(t, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if want := testdata(t, name+".signed"); !bytes.Equal(text, want) {
			t.Errorf("%s: rebuilt text\n%q\nwant\n%q", name, text, want)
		}
		if want := testdata(t, name+".sig"); !bytes.Equal(sig.armor, want) {
			t.Errorf("%s: armor\n%s\nwant\n%s", name, sig.armor, want)
		}
	}
}

// small is an article with few headers and a well-formed X-PGP-Sig.
const small = "Subject: \t cmsg \r\n\tnewgroup a.b  \r\n" +
	"control: newgroup a.b\r\n" +
	"Message-ID: <1@a>\r\n" +
	"Date: Thu, 18 Jun 2026 07:31:23 +0200\r\n" +
	"X-Other: 1\r\nX-Other: 2\r\n" +
	"X-PGP-Sig: 2.6.3 Subject,Control,Message-ID,Date,Sender\r\n\tiBYDBQFqM4MVdTbqtdMDPJkBAetoAAj/\r\n\t=ybqn\r\n" +
	"\r\n" +
	"- one \t\r\n.two\r\n\r\nthree \r\n \r\n"

func TestSignedTextFollowsPgpverify(t *testing.T) {
	_, text, err := signedMessage([]byte(small))
	if err != nil {
		t.Fatal(err)
	}
	// The case of a name is that in X-PGP-Sig, an absent header is empty, and
	// blanks at the ends of lines go.
	want := "X-Signed-Headers: Subject,Control,Message-ID,Date,Sender\n" +
		"Subject: \t cmsg\n\tnewgroup a.b\n" +
		"Control: newgroup a.b\n" +
		"Message-ID: <1@a>\n" +
		"Date: Thu, 18 Jun 2026 07:31:23 +0200\n" +
		"Sender:\n" +
		"\n- one\n.two\n\nthree\n\n"
	if string(text) != want {
		t.Errorf("rebuilt text\n%q\nwant\n%q", text, want)
	}
}

func TestHostileSignatureHeaders(t *testing.T) {
	const list, sig = "Subject,Control,Message-ID,Date,Sender", "iBYDBQFqM4MVdTbqtdMDPJkBAetoAAj/\r\n\t=ybqn"
	line := strings.Repeat("A", armorLine)
	for _, test := range []struct{ name, old, new, want string }{
		{"no signature", "X-PGP-Sig:", "X-Sig:", "no X-PGP-Sig"},
		{"two signatures", "X-Other: 1", "x-pgp-sig: 1", "more than one X-PGP-Sig"},
		{"no value", "2.6.3 " + list + "\r\n\t" + sig, "", "incomplete"},
		{"no base64", sig, "=ybqn", "incomplete"},
		{"too long", sig, strings.Repeat(line+"\r\n\t", 130) + sig, "too long"},
		{"control character in the version", "2.6.3", "2.6\x1b3", "version"},
		{"long version", "2.6.3", strings.Repeat("2", maxToken+1), "version"},
		{"too many headers", list, list + strings.Repeat(",X", maxSignedHeaders), "too many"},
		{"empty name", list, list + ",", "malformed header name"},
		{"colon in a name", list, list + ",X:Y", "malformed header name"},
		{"name that is not ASCII", list, list + ",Ü", "malformed header name"},
		{"name twice", list, list + ",control", "names the header control twice"},
		{"short line before the last", sig, "iBYDBQFqM4MVdTbqtdMDPJkBAetoAAj/\r\n\t" + sig, "wrong length"},
		{"long line", sig, line + sig, "wrong length"},
		{"not base64", sig, "iQ-V\r\n\t=ybqn", "not base64"},
		{"end of the armor", sig, "-----END\r\n\t=ybqn", "not base64"},
		{"padding in the middle", sig, line[:63] + "=\r\n\t" + sig, "not base64"},
		{"no checksum", sig, "iBYDBQFqM4MVdTbqtdMDPJkBAetoAAj/\r\n\tiBYDBQFqM4MVdTbqtdMDPJkBAetoAAj/", "no checksum"},
		{"long checksum", sig, "iBYDBQFqM4MVdTbqtdMDPJkBAetoAAj/\r\n\t=ybqnybqn", "no checksum"},
		{"wrong checksum", "=ybqn", "=AAAA", "checksum is wrong"},
		{"signed header twice", "X-Other: 1", "Subject: other", "Subject occurs more than once"},
		{"signed header twice in another case", "X-Other: 1", "CONTROL: rmgroup a.b", "Control occurs more than once"},
		{"header without a blank", "control: ", "control:", "Control is malformed"},
		{"line of blanks in a header", "X-Other: 1", "Sender: a\r\n \t", "Sender is malformed"},
		{"Control not signed", "Subject,Control,", "Subject,", "does not cover Control"},
		{"Control signed and absent", "control:", "X-Control:", "does not cover Control"},
		{"no end of the headers", "\r\n\r\n", "\r\n", "no empty line"},
	} {
		if !strings.Contains(small, test.old) {
			t.Fatalf("%s: %q is not in the article", test.name, test.old)
		}
		raw := strings.Replace(small, test.old, test.new, 1)
		if test.name == "no end of the headers" {
			raw = strings.ReplaceAll(small, test.old, test.new)
		}
		_, text, err := signedMessage([]byte(raw))
		if err == nil || !strings.Contains(err.Error(), test.want) || text != nil {
			t.Errorf("%s: error %v, want %q", test.name, err, test.want)
		}
		if errors.Is(err, errNotCovered) || errors.Is(err, errUnsigned) != (test.name == "no signature") {
			t.Errorf("%s: wrong kind of error: %v", test.name, err)
		}
	}
}

func TestReplayHeadersMustBeSigned(t *testing.T) {
	for _, name := range []string{"Message-ID", "Date"} {
		unsigned := strings.Replace(small, ","+name, "", 1)
		absent := strings.Replace(small, "\r\n"+name+":", "\r\nX-"+name+":", 1)
		for _, raw := range []string{unsigned, absent} {
			if _, _, err := signedMessage([]byte(raw)); !errors.Is(err, errNotCovered) || !strings.Contains(err.Error(), name) {
				t.Errorf("%s: error %v", name, err)
			}
		}
	}
}

// A header of many short lines must not take time that grows with their square:
// anyone can send one, and it is read before the signature is.
func TestManyContinuationLines(t *testing.T) {
	t.Parallel()
	raw := strings.Replace(small, "X-Other: 1\r\n", "X-Other: 1\r\n"+strings.Repeat(" x\r\n", 1<<19), 1)
	began := time.Now()
	fields := readFields(raw)
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("%d KiB of headers took %s", len(raw)>>10, took)
	}
	if got := fields["x-other"]; got.count != 2 || got.value != "2" {
		t.Errorf("the last of two headers: %.20q, %d", got.value, got.count)
	}
	if got := readFields("A: 1\r\n\t2\r\n 3 \r\nB:x\r\n y\r\nC: z\r\n \t\r\n w"); got["a"] != (field{"1\n\t2\n 3 ", 1, true}) ||
		got["b"] != (field{"\n y", 1, false}) || got["c"] != (field{"z\n \t\n w", 1, false}) {
		t.Errorf("continued headers: %+v", got)
	}
}

// NNTP refuses a CR or LF alone. If one got here, the signed text would not show
// whether it ends a line, and a checkgroups could lose groups.
func TestLineEndsAreCRLF(t *testing.T) {
	for _, test := range []struct{ old, new string }{
		{".two\r\n", ".two\n"},
		{".two\r\n", ".two\r\r\n"},
		{"X-Other: 1", "X-Other: 1\nX-More: 2"},
		{"<1@a>", "<1@a>\r"},
	} {
		raw := strings.Replace(small, test.old, test.new, 1)
		if _, _, err := signedMessage([]byte(raw)); err == nil || raw == small || refused(err).Outcome != Bad {
			t.Errorf("%q: %v", test.new, err)
		}
	}
}

// FuzzSignedMessage checks what must hold for any article: the text and the
// armor keep their form, and both are bounded by the article.
func FuzzSignedMessage(f *testing.F) {
	f.Add([]byte(small))
	for _, name := range messages {
		f.Add(article(f, name))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		sig, text, err := signedMessage(raw)
		if err != nil {
			if text != nil {
				t.Fatal("an error comes with a text")
			}
			return
		}
		if len(text) > len(raw)+maxSignatureHeader+3*maxSignedHeaders+20 {
			t.Errorf("%d bytes from an article of %d", len(text), len(raw))
		}
		if !bytes.HasPrefix(text, []byte("X-Signed-Headers: ")) || bytes.Contains(text, []byte(" \n")) || bytes.Contains(text, []byte("\t\n")) {
			t.Errorf("malformed text %q", text)
		}
		lines := strings.Split(string(sig.armor), "\n")
		if len(lines) < 7 || lines[0] != "-----BEGIN PGP SIGNATURE-----" || !strings.HasPrefix(lines[1], "Version: ") ||
			lines[2] != "" || lines[len(lines)-2] != "-----END PGP SIGNATURE-----" || lines[len(lines)-1] != "" {
			t.Fatalf("malformed armor %q", sig.armor)
		}
		for _, line := range lines[3 : len(lines)-2] {
			if line == "" || strings.Trim(line, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/=") != "" {
				t.Fatalf("malformed armor %q", sig.armor)
			}
		}
	})
}
