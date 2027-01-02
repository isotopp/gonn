package article_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/articletext"
)

const fuzzHeader = "Path: a!not-for-mail\r\nFrom: A <a@example.org>\r\nNewsgroups: local.test\r\n" +
	"Subject: x\r\nDate: Wed, 30 Dec 2026 11:25:01 -0000\r\nMessage-ID: <x@example.org>\r\n"

func fuzzSeeds(f *testing.F) {
	for _, extra := range []string{"", " folded\r\n", "Control: cancel <y@example.org>\r\n", "Supersedes: <y@example.org>\r\n",
		"Approved: m@example.org\r\n", "Followup-To: poster\r\n", "Cancel-Lock: sha256:AAAA (c)\r\n", "X:\r\n \r\n",
		"Content-Type: multipart/mixed; boundary=b\r\n", "content-type: text/plain\r\nContent-Type: text/html\r\n"} {
		f.Add([]byte(fuzzHeader + extra + "\r\nbody\r\n"))
		f.Add([]byte(extra + fuzzHeader + "\r\nbody\r\n"))
	}
	f.Add([]byte(strings.Replace(fuzzHeader, "Path: a", "Path:\r\n a", 1) + "\r\n"))
	f.Add([]byte("From: a@example.org\r\nNewsgroups: local.test\r\nSubject: x\r\n\r\nbody\r\n"))
}

// FuzzParse checks that what Parse accepts is read alike by articletext.Fields,
// which the newsreader, the header file and the filter use, and that the relayed
// article says the same with a longer Path.
func FuzzParse(f *testing.F) {
	fuzzSeeds(f)
	f.Fuzz(func(t *testing.T, raw []byte) {
		parsed, err := article.Parse(raw)
		if err != nil {
			return
		}
		header, _, _ := bytes.Cut(raw, []byte("\r\n\r\n"))
		names := []string{"path", "from", "newsgroups", "subject", "date", "message-id", "control", "supersedes", "approved",
			"followup-to", "content-type", "content-transfer-encoding", "references", "cancel-lock", "x-pgp-sig"}
		fields := articletext.Fields(header, names...)
		squeeze := func(text string) string { return strings.Join(strings.Fields(text), " ") }
		for _, name := range names {
			if got, want := squeeze(string(fields[name])), squeeze(parsed.Headers.Get(name)); got != want {
				t.Errorf("%s: Fields has %q, Parse has %q", name, got, want)
			}
		}
		relayed, after, err := article.RelayPath(raw, parsed, "news.example.net", []string{"peer.example"})
		if err != nil {
			t.Fatalf("RelayPath: %v", err)
		}
		again, err := article.Parse(relayed)
		if err != nil {
			t.Fatalf("the relayed article does not parse: %v\n%q", err, relayed)
		}
		if again.MessageID != parsed.MessageID || strings.Join(again.Path, "!") != strings.Join(after.Path, "!") ||
			strings.Join(again.Newsgroups, ",") != strings.Join(parsed.Newsgroups, ",") || again.Approved() != parsed.Approved() ||
			len(again.Headers) != len(parsed.Headers) {
			t.Errorf("relayed: %+v, want %+v", again, after)
		}
		for name, values := range parsed.Headers {
			if name != "Path" && strings.Join(again.Headers[name], "\x00") != strings.Join(values, "\x00") {
				t.Errorf("relayed %s: %q, want %q", name, again.Headers[name], values)
			}
		}
	})
}

// FuzzPost checks that a post which is completed and injected parses, and that its
// body and its target are kept.
func FuzzPost(f *testing.F) {
	fuzzSeeds(f)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, raw []byte) {
		proto, err := article.CompletePost(raw, "news.example.net", now)
		if err != nil {
			return
		}
		post, err := proto.Inject("news.example.net", article.PostingTrace{}, "account", [32]byte{1})
		if err != nil {
			return
		}
		parsed, err := article.Parse(post.Raw)
		if err != nil {
			t.Fatalf("the injected post does not parse: %v\n%q", err, post.Raw)
		}
		if parsed.MessageID != post.Parsed.MessageID || strings.Join(parsed.Newsgroups, ",") != strings.Join(post.Parsed.Newsgroups, ",") {
			t.Errorf("parsed %+v, want %+v", parsed, post.Parsed)
		}
		for _, name := range []string{"Injection-Info", "Path", "Cancel-Lock"} {
			if n := len(parsed.Headers.Values(name)); n != 1 {
				t.Errorf("%d fields %s in %q", n, name, post.Raw)
			}
		}
		_, body, _ := bytes.Cut(raw, []byte("\r\n\r\n"))
		if _, got, _ := bytes.Cut(post.Raw, []byte("\r\n\r\n")); !bytes.Equal(got, body) {
			t.Errorf("body %q, want %q", got, body)
		}
	})
}

// FuzzEntity checks that reading the body of a control message ends.
func FuzzEntity(f *testing.F) {
	f.Add("multipart/mixed; boundary=b", "", []byte("--b\r\nContent-Type: application/news-groupinfo\r\n\r\nx\r\n--b--\r\n"))
	f.Add("application/news-groupinfo", "base64", []byte("QUJD\r\n"))
	f.Add("application/news-groupinfo", "quoted-printable", []byte("a=20=\r\nb\r\n"))
	f.Fuzz(func(t *testing.T, kind, encoding string, body []byte) {
		content, found, err := article.Entity(map[string][]string{"Content-Type": {kind}, "Content-Transfer-Encoding": {encoding}}, body, "application/news-groupinfo")
		if found && err != nil || !found && len(content) != 0 && err == nil || len(content) > len(body) {
			t.Errorf("found=%v err=%v %d bytes of %d", found, err, len(content), len(body))
		}
	})
}
