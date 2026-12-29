package articletext

import (
	"testing"
	"time"
)

func TestFields(t *testing.T) {
	t.Parallel()
	header := "SUBJECT: one\r\n two\r\nX-Subject-Of-Something: no\r\n more\r\nSubject: again\r\n\tand again\r\nfrom:x\r\nbroken\r\nDate: now"
	fields := Fields([]byte(header), "subject", "from", "references")
	if len(fields) != 2 || string(fields["subject"]) != " one two" || string(fields["from"]) != "x" {
		t.Fatalf("got %q", fields)
	}
}

func TestSplitAuthor(t *testing.T) {
	t.Parallel()
	for from, want := range map[string][2]string{
		"":                                {"", ""},
		"a@example.net":                   {"", "a@example.net"},
		"Anna Beta <a@example.net>":       {"Anna Beta", "a@example.net"},
		`"Beta, Anna" <a@example.net>`:    {"Beta, Anna", "a@example.net"},
		"a@example.net (Anna (B) Beta)":   {"Anna (B) Beta", "a@example.net"},
		"A <a@example.net>, B <b@ex.net>": {"A", "a@example.net"},
	} {
		if name, address := SplitAuthor(from); name != want[0] || address != want[1] {
			t.Errorf("%q gives %q and %q; want %q", from, name, address, want)
		}
	}
	// The decoder puts a name with special characters into quotation marks, so
	// that it stays one name.
	decoded := DecodeField("From", []byte(" =?utf-8?q?M=C3=BCller=2C_Hans_=3Cx=40y=3E?= <hans@example.net>"))
	if name, address := SplitAuthor(decoded); name != "Müller, Hans <x@y>" || address != "hans@example.net" {
		t.Errorf("%q gives %q and %q", decoded, name, address)
	}
}

func TestSentDate(t *testing.T) {
	t.Parallel()
	const date, dayLater, longAgo = "Tue, 29 Dec 2026 12:00:00 +0100", "Wed, 30 Dec 2026 12:00:01 +0100", "Wed, 01 Jan 1969 12:00:00 GMT"
	want := time.Date(2026, 12, 29, 11, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		date, injected string
		want           time.Time
	}{
		{" " + date, "", want},
		{date, longAgo, time.Unix(0, 0).UTC()},
		{dayLater, date, want},
		{longAgo, date, want},
		{"nonsense", date, want},
		{"nonsense", "", time.Unix(0, 0).UTC()},
	} {
		if got := SentDate(test.date, test.injected); !got.Equal(test.want) {
			t.Errorf("Date %q with Injection-Date %q gives %v; want %v", test.date, test.injected, got, test.want)
		}
	}
}
