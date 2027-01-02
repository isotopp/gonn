package moderators_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/moderators"
)

func parse(t *testing.T, text string) moderators.List {
	t.Helper()
	list, err := moderators.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// The address of a group: the first matching line, %s the group's name
// with dots changed to dashes, %% a percent sign (RFC 6048 §2.4.2). The
// first four cases are the table of §2.4.3.
func TestAddress(t *testing.T) {
	const rfc = "foo.bar:announce@example.com\nlocal.*:%s@localhost\n*:%s@moderators.example.com\n"
	const inn = "## INN's sample lines.\n\nfido7.*:%s@fido7.org\nperl.*:news-moderator-%s@perl.org\n*:%s@moderators.isc.org\n"
	for _, test := range []struct {
		name, list, group, want string
	}{
		{"RFC exact name", rfc, "foo.bar", "announce@example.com"},
		{"RFC hierarchy", rfc, "local.test", "local-test@localhost"},
		{"RFC default", rfc, "alt.dev.null", "alt-dev-null@moderators.example.com"},
		{"RFC dash in the name", rfc, "alt.test-me", "alt-test-me@moderators.example.com"},
		{"INN fido7", inn, "fido7.ru.announce", "fido7-ru-announce@fido7.org"},
		{"INN perl", inn, "perl.announce", "news-moderator-perl-announce@perl.org"},
		{"INN default", inn, "comp.lang.c.moderated", "comp-lang-c-moderated@moderators.isc.org"},
		{"first line wins over a more specific one", "*:a@example.com\nfoo.bar:b@example.com\n", "foo.bar", "a@example.com"},
		{"several patterns", "foo.*, bar.*,!bar.x:a@example.com\nbar.*:b@example.com\n", "bar.y", "a@example.com"},
		{"an excluded group goes on to the next line", "foo.*,bar.*,!bar.x:a@example.com\nbar.*:b@example.com\n", "bar.x", "b@example.com"},
		{"no match", "foo.*:a@example.com\n", "bar.x", ""},
		{"percent sign", "*:a%%b@example.com\n", "foo.bar", "a%b@example.com"},
		{"percent sign before s", "*:%%s@example.com\n", "foo.bar", "%s@example.com"},
		{"percent signs around the name", "*:%%%s%%@example.com\n", "foo.bar", "%foo-bar%@example.com"},
		{"case, digits and signs are kept", "*:%s@example.com\n", "Foo.c++.a_1", "Foo-c++-a_1@example.com"},
		{"blanks around the line", " \t*:a@example.com \t\r\n", "foo.bar", "a@example.com"},
		{"hash in the address", "*:a#b@example.com\n", "foo.bar", "a#b@example.com"},
		{"a name that is no group", "*:%s@example.com\n", "foo bar", ""},
		{"a name with a second recipient", "*:%s@example.com\n", "a@b,c", ""},
		{"a name with a header", "*:%s@example.com\n", "a\r\nBcc: b", ""},
		{"empty list", "", "foo.bar", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := parse(t, test.list).Address(test.group)
			if got != test.want || (err == nil) != (test.want != "") {
				t.Fatalf("address %q, %v; want %q", got, err, test.want)
			}
		})
	}
	// The list gonn init writes.
	list := parse(t, moderators.Default)
	for group, want := range map[string]string{
		"de.answers":            "de-answers@moderators.dana.de",
		"fj.comp.lang.c":        "fj-comp-lang-c@moderators.fj-news.org",
		"nl.announce":           "nl-announce@nl.news-admin.org",
		"perl.announce":         "news-moderator-perl-announce@perl.org",
		"comp.lang.c.moderated": "comp-lang-c-moderated@moderators.isc.org",
	} {
		if got, err := list.Address(group); got != want {
			t.Errorf("default list: %s gives %q, %v; want %q", group, got, err, want)
		}
	}
	if got, err := (moderators.List{}).Address("foo.bar"); err == nil {
		t.Fatalf("no list gives %q", got)
	}
	// RFC 5321 §4.5.3.1.1 limits a local part to 64 bytes.
	list = parse(t, "*:%s@example.com\n")
	if got, err := list.Address(strings.Repeat("x", 64)); err != nil {
		t.Errorf("64 bytes: %q, %v", got, err)
	}
	if got, err := list.Address(strings.Repeat("x", 65)); err == nil || !strings.Contains(err.Error(), "cannot be used") {
		t.Errorf("65 bytes: %q, %v", got, err)
	}
}

// An invalid line is refused with its number. The address must be an
// plain envelope address (submission.CheckAddress) once %s is replaced.
func TestParseRefusesInvalidLines(t *testing.T) {
	for _, test := range []struct {
		name, line, reason string
	}{
		{"no colon", "foo.bar", "want <patterns>:<address>"},
		{"no patterns", ":a@example.com", "no group pattern"},
		{"no address", "foo.bar:", "not a valid address"},
		{"a star inside a name", "foo.b*:a@example.com", `invalid group pattern "foo.b*"`},
		{"a question mark", "foo.?:a@example.com", `invalid group pattern "foo.?"`},
		{"a character class", "foo.[ab]:a@example.com", `invalid group pattern "foo.[ab]"`},
		{"an empty pattern", "foo.*,:a@example.com", `invalid group pattern ""`},
		{"only exclusions", "!foo.*:a@example.com", "selects no group"},
		{"%s twice", "*:%s-%s@example.com", "%s more than once"},
		{"a percent sign alone", "*:a%b@example.com", "write % as %%"},
		{"a capital %S", "*:%S@example.com", "write % as %%"},
		{"a percent sign at the end", "*:a@example.com%", "write % as %%"},
		{"no domain", "*:%s", "not a valid address"},
		{"an empty domain", "*:%s@", "not a valid address"},
		{"an empty local part", "*:@example.com", "not a valid address"},
		{"two addresses", "*:a@example.com,b@example.com", "not a valid address"},
		{"a display name", "*:Mod<a@example.com>", "not a valid address"},
		{"a blank before the address", "*: a@example.com", "not a valid address"},
		{"a comment after the address", "*:a@example.com # moderator", "not a valid address"},
		{"an RFC 5322 comment", "*:a@example.com(x)", "not a valid address"},
		{"a blank in quotes", `*:"a b"@example.com`, "not a valid address"},
		{"an open quote", `*:"a@example.com`, "not a valid address"},
		{"an open quoted pair", `*:"a\"@example.com`, "not a valid address"},
		{"a leading dot", "*:.a@example.com", "not a valid address"},
		{"two dots", "*:a..b@example.com", "not a valid address"},
		{"a trailing dot", "*:a@example.com.", "not a valid address"},
		{"a domain literal", "*:a@[127.0.0.1]", "not a valid address"},
		{"a domain that is no host name", "*:a@b_c.example", "not a valid address"},
		{"the name in the domain", "*:mod@%s.example.com", "not a valid address"},
		{"a quoted local part", `*:"a"@example.com`, "not a valid address"},
		{"a local part over 64 bytes", "*:" + strings.Repeat("a", 65) + "@example.com", "not a valid address"},
		{"not ASCII", "*:grüße@example.com", "not a valid address"},
		{"a control character", "*:a\x00@example.com", "U+0000"},
		{"a lone CR", "*:a@example.com\rBcc", "U+000D"},
		{"not UTF-8", "# Gr\xfc\xdfe", "not valid UTF-8"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := moderators.Parse([]byte("# list\nok.*:ok@example.com\n" + test.line + "\n"))
			if err == nil || !strings.Contains(err.Error(), "line 3 of the moderators list") || !strings.Contains(err.Error(), test.reason) {
				t.Fatalf("error %v; want line 3 and %q", err, test.reason)
			}
		})
	}
	if _, err := moderators.Parse([]byte(strings.Repeat("#", moderators.MaxBytes+1))); err == nil || !strings.Contains(err.Error(), "more than 65536") {
		t.Fatalf("large list: %v", err)
	}
}

// Text keeps comments and blank lines. Published leaves them out and
// gives RFC 6048 §2.4.2 lines: a wildmat, in which the last matching term
// counts (RFC 3977 §4.2), a colon and the template, without blanks.
func TestTextAndPublished(t *testing.T) {
	list := parse(t, "# a\r\n\r\n foo.lang.*, !foo.* , *:%%%s@example.com\r\n# b\nfoo.bar:x+y@example.com")
	if want := "# a\n\n foo.lang.*, !foo.* , *:%%%s@example.com\n# b\nfoo.bar:x+y@example.com\n"; !list.IsSet() || list.Text() != want {
		t.Errorf("text %q, want %q", list.Text(), want)
	}
	if got, want := list.Published(), "*,!foo.*,foo.lang.*:%%%s@example.com\nfoo.bar:x+y@example.com\n"; got != want {
		t.Errorf("published %q, want %q", got, want)
	}
	if list := parse(t, "# only a comment\n"); !list.IsSet() || list.Published() != "" {
		t.Errorf("a list of comments: set %v, published %q", list.IsSet(), list.Published())
	}
}

// nnrp/moderators: no list without the file, else the list or an error
// naming the file and the line.
func TestLoad(t *testing.T) {
	site := t.TempDir()
	if list, err := moderators.Load(site); err != nil || list.IsSet() {
		t.Fatalf("without a file: %v, %v", list.IsSet(), err)
	}
	path := filepath.Join(site, moderators.File)
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("")
	if list, err := moderators.Load(site); err != nil || !list.IsSet() {
		t.Fatalf("empty file: %v, %v; want an empty list", list.IsSet(), err)
	}
	write("*:a@example.com\n")
	if list, err := moderators.Load(site); err != nil || list.Text() != "*:a@example.com\n" {
		t.Fatalf("list %q, %v", list.Text(), err)
	}
	write("*:a@example.com\nfoo\n")
	if _, err := moderators.Load(site); err == nil || !strings.Contains(err.Error(), path+": line 2") {
		t.Fatalf("invalid file: %v; want the file and line 2", err)
	}
}
