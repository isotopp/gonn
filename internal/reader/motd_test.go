package reader_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/reader"
)

// The message of the day (RFC 6048 §2.5, US-10): UTF-8, no control
// characters but TAB and line ends, at most 64 KiB. Lines end in LF in
// the file; a CRLF is read as LF and a missing last line end is added.
func TestParseMotd(t *testing.T) {
	for _, test := range []struct {
		name, data, text string
	}{
		{"empty", "", ""},
		{"one line", "Welcome", "Welcome\n"},
		{"lines", "Welcome\n\nto gonn\n", "Welcome\n\nto gonn\n"},
		{"CRLF", "Welcome\r\nto gonn\r\n", "Welcome\nto gonn\n"},
		{"TAB and UTF-8", "Grüße\taus Köln\n", "Grüße\taus Köln\n"},
		{"dot", ".\n.. and more\n", ".\n.. and more\n"},
		{"at the limit", strings.Repeat("x", 64<<10-1) + "\n", strings.Repeat("x", 64<<10-1) + "\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			motd, err := reader.ParseMotd([]byte(test.data))
			if err != nil {
				t.Fatal(err)
			}
			if !motd.IsSet() || motd.Text() != test.text {
				t.Fatalf("message %v %q, want set %q", motd.IsSet(), motd.Text(), test.text)
			}
		})
	}
	for _, test := range []struct {
		name, data, reason string
	}{
		{"not UTF-8", "Welcome\nGr\xfc\xdfe\n", "line 2 of the message of the day is not valid UTF-8"},
		{"BEL", "Welcome\a\n", "line 1 of the message of the day has the control character U+0007"},
		{"NUL", "a\nb\x00\n", "line 2 of the message of the day has the control character U+0000"},
		{"ESC", "\x1b[1mbold\n", "line 1 of the message of the day has the control character U+001B"},
		{"lone CR", "a\rb\n", "line 1 of the message of the day has the control character U+000D"},
		{"DEL", "a\x7f\n", "line 1 of the message of the day has the control character U+007F"},
		{"C1", "a\u0085\n", "line 1 of the message of the day has the control character U+0085"},
		{"too large", strings.Repeat("x", 64<<10) + "\n", "65537 bytes, more than 65536"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := reader.ParseMotd([]byte(test.data)); err == nil || !strings.Contains(err.Error(), test.reason) {
				t.Fatalf("error %v, want it to say %q", err, test.reason)
			}
		})
	}
}

// motd.txt in the nnrp directory: none without the file, the message with
// it, the reason, naming the file, for an invalid one.
func TestLoadMotd(t *testing.T) {
	site := t.TempDir()
	motd, err := reader.LoadMotd(site)
	if err != nil || motd.IsSet() {
		t.Fatalf("without motd.txt: %v, %v; want no message", motd.IsSet(), err)
	}
	path := filepath.Join(site, reader.MotdFile)
	if err := os.WriteFile(path, []byte("Welcome\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if motd, err := reader.LoadMotd(site); err != nil || !motd.IsSet() || motd.Text() != "Welcome\n" {
		t.Fatalf("with motd.txt: %v %q, %v", motd.IsSet(), motd.Text(), err)
	}
	if err := os.WriteFile(path, []byte("bell\a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.LoadMotd(site); err == nil || !strings.Contains(err.Error(), reader.MotdFile) ||
		!strings.Contains(err.Error(), "U+0007") {
		t.Fatalf("invalid motd.txt: %v; want the file and the reason", err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("x", 1<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.LoadMotd(site); err == nil || !strings.Contains(err.Error(), "more than 65536") {
		t.Fatalf("large motd.txt: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.LoadMotd(site); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("motd.txt a directory: %v", err)
	}
}
