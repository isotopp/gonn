//go:build conformance

package conformance

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

var corpusNow = time.Date(2026, 12, 14, 10, 30, 0, 0, time.UTC)

func corpusFile(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(text)} }

// The header comment names the case and its RFC section; the article after
// it gets CRLF line ends, whether the file has LF or CRLF.
func TestParseCorpusFile(t *testing.T) {
	for _, tc := range []struct{ name, text string }{
		{"LF", "# case: A minimal article\n# rfc: RFC 5536 section 3.1\nSubject: x\n\nbody\n"},
		{"CRLF", "# case: A minimal article\r\n# rfc: RFC 5536 section 3.1\r\nSubject: x\r\n\r\nbody\r\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := parseCorpusFile("minimal.txt", []byte(tc.text))
			if err != nil {
				t.Fatal(err)
			}
			if c.Name != "minimal" || c.Case != "A minimal article" || c.RFC != "RFC 5536 section 3.1" {
				t.Fatalf("case = %+v", c)
			}
			if got := string(c.template); got != "Subject: x\r\n\r\nbody\r\n" {
				t.Fatalf("article = %q", got)
			}
		})
	}
}

func TestParseCorpusFileRefusesIncompleteFiles(t *testing.T) {
	for _, tc := range []struct{ name, text, want string }{
		{"no case", "# rfc: RFC 5536\nSubject: x\n", "case"},
		{"no rfc", "# case: x\nSubject: x\n", "rfc"},
		{"no article", "# case: x\n# rfc: RFC 5536\n", "no article"},
		{"unknown key", "# case: x\n# rfc: y\n# expect: z\nSubject: x\n", "expect"},
		{"comment without key", "# case: x\n# rfc: y\n# just words\nSubject: x\n", "just words"},
		{"no final line end", "# case: x\n# rfc: y\nSubject: x\n\nbody", "line end"},
		{"bare CR", "# case: x\n# rfc: y\nSubject: x\r\rbody\n", "bare CR"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseCorpusFile("bad.txt", []byte(tc.text))
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "bad.txt") {
				t.Fatalf("error = %v, want one naming bad.txt and %q", err, tc.want)
			}
		})
	}
}

// The corpus is every .txt file of the directory, in name order.
func TestLoadCorpus(t *testing.T) {
	fsys := fstest.MapFS{
		"b.txt":     corpusFile("# case: B\n# rfc: R\nSubject: b\n"),
		"a.txt":     corpusFile("# case: A\n# rfc: R\nSubject: a\n"),
		"README.md": corpusFile("not an article"),
	}
	cases, err := loadCorpus(fsys)
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 2 || cases[0].Name != "a" || cases[1].Name != "b" {
		t.Fatalf("cases = %+v", cases)
	}
	fsys["c.txt"] = corpusFile("Subject: c\n")
	if _, err := loadCorpus(fsys); err == nil || !strings.Contains(err.Error(), "c.txt") {
		t.Fatalf("error = %v, want one naming c.txt", err)
	}
	if _, err := loadCorpus(fstest.MapFS{}); err == nil {
		t.Fatal("an empty corpus loaded")
	}
}

func TestRenderPlaceholders(t *testing.T) {
	c, err := parseCorpusFile("place.txt", []byte("# case: x\n# rfc: y\n"+
		"Path: {{SELF}}!origin!not-for-mail\n"+
		"Message-ID: {{ID}}\n"+
		"Supersedes: {{ID other}}\n"+
		"Date: {{DATE}}\n"+
		"X-GMT: {{DATE GMT}}\n"+
		"X-Zone: {{DATE +0100}}\n"+
		"X-EST: {{DATE EST}}\n"+
		"X-Future: {{DATE GMT +48h}}\n"+
		"X-Past: {{DATE -2400h}}\n"+
		"X-Fill: {{X*5}}\n"+
		"Newsgroups: {{GROUPS 3}}\n"+
		"\n"+
		"{{TAG}} {{RUN}}\n"))
	if err != nil {
		t.Fatal(err)
	}
	id, raw, err := c.render(renderContext{Direction: "g2i", Self: "self.test", Now: corpusNow})
	if err != nil {
		t.Fatal(err)
	}
	if id != messageID("place-g2i") {
		t.Fatalf("id = %q", id)
	}
	want := "Path: self.test!origin!not-for-mail\r\n" +
		"Message-ID: " + id + "\r\n" +
		"Supersedes: " + messageID("other-g2i") + "\r\n" +
		"Date: Mon, 14 Dec 2026 10:30:00 +0000\r\n" +
		"X-GMT: Mon, 14 Dec 2026 10:30:00 GMT\r\n" +
		"X-Zone: Mon, 14 Dec 2026 11:30:00 +0100\r\n" +
		"X-EST: Mon, 14 Dec 2026 05:30:00 EST\r\n" +
		"X-Future: Wed, 16 Dec 2026 10:30:00 GMT\r\n" +
		"X-Past: Sat, 05 Sep 2026 10:30:00 +0000\r\n" +
		"X-Fill: xxxxx\r\n" +
		"Newsgroups: local.one,local.fill-002,local.fill-003\r\n" +
		"\r\n" +
		"place-g2i " + runID + "\r\n"
	if string(raw) != want {
		t.Fatalf("article:\n%q\nwant:\n%q", raw, want)
	}
}

// A case may give its own Message-ID form, such as one without "@".
func TestRenderOwnMessageID(t *testing.T) {
	c, err := parseCorpusFile("no-at.txt", []byte("# case: x\n# rfc: y\n# id: <{{TAG}}.{{RUN}}>\nMessage-ID: {{ID}}\n"))
	if err != nil {
		t.Fatal(err)
	}
	id, raw, err := c.render(renderContext{Direction: "i2g", Self: "s", Now: corpusNow})
	if err != nil {
		t.Fatal(err)
	}
	if want := "<no-at-i2g." + runID + ">"; id != want || string(raw) != "Message-ID: "+want+"\r\n" {
		t.Fatalf("id %q, article %q", id, raw)
	}
}

func TestRenderRefusesUnknownPlaceholders(t *testing.T) {
	for _, text := range []string{"{{NOPE}}", "{{DATE PST}}", "{{X*}}", "{{GROUPS x}}", "{{ID}", "{{DATE +1h +2h}}"} {
		c, err := parseCorpusFile("bad.txt", []byte("# case: x\n# rfc: y\nSubject: "+text+"\n"))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := c.render(renderContext{Direction: "g2i", Self: "s", Now: corpusNow}); err == nil {
			t.Errorf("render of %q succeeded", text)
		}
	}
}

// Every corpus file loads and renders in both directions, and each
// direction gives every case its own Message-ID.
func TestCorpusRenders(t *testing.T) {
	cases, err := loadCorpus(os.DirFS(corpusDir))
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]string)
	for _, c := range cases {
		for _, dir := range transitDirections {
			id, raw, err := c.render(renderContext{Direction: dir.Tag, Self: dir.First.Identity, Now: corpusNow})
			if err != nil {
				t.Errorf("%s %s: %v", c.Name, dir.Tag, err)
				continue
			}
			if other, dup := seen[id]; dup {
				t.Errorf("%s %s has the Message-ID of %s", c.Name, dir.Tag, other)
			}
			seen[id] = c.Name
			if !strings.Contains(string(raw), "\r\n") || strings.Contains(strings.ReplaceAll(string(raw), "\r\n", ""), "\n") {
				t.Errorf("%s %s: line ends are not CRLF", c.Name, dir.Tag)
			}
		}
	}
}

// The fault test changes one case on the fly; the change must hit exactly
// one place.
func TestWithReplacement(t *testing.T) {
	c, err := parseCorpusFile("valid.txt", []byte("# case: x\n# rfc: y\nNewsgroups: local.one\n\nlocal.one\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.withReplacement("fault", "local.one", "local.two"); err == nil {
		t.Fatal("a replacement that matches twice succeeded")
	}
	changed, err := c.withReplacement("fault", "Newsgroups: local.one", "Newsgroups: local.two")
	if err != nil {
		t.Fatal(err)
	}
	if changed.Name != "fault" || string(changed.template) != "Newsgroups: local.two\r\n\r\nlocal.one\r\n" || string(c.template) != "Newsgroups: local.one\r\n\r\nlocal.one\r\n" {
		t.Fatalf("changed %+v, original %+v", changed, c)
	}
}
