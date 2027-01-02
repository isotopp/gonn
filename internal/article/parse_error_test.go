package article_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/article"
)

// An article can have several faults, and Parse names the one that says
// least about other copies of it: a header it cannot read, then the
// Message-ID, then Path, which differs in each peer's copy, and only then
// any other field. The text is the first fault found.
func TestParseErrorFaults(t *testing.T) {
	const id, path, date = "Message-ID: <header-bytes@example.net>\r\n", "Path: source.example!not-for-mail\r\n", "Date: Mon, 14 Dec 2026 10:00:00 +0000\r\n"
	replace := func(old, new string) string {
		return strings.Replace(string(transitHeaders("")), old, new, 1)
	}
	badDate := func(raw string) string { return strings.Replace(raw, date, "Date: yesterday\r\n", 1) }
	for name, test := range map[string]struct {
		raw   string
		fault article.Fault
		text  string
	}{
		"empty":                     {"", article.FaultHeader, "missing header and body separator"},
		"no separator":              {strings.TrimSuffix(string(transitHeaders("")), "\r\nBody\r\n"), article.FaultHeader, "missing header and body separator"},
		"bare LF":                   {replace("Subject: Fixture", "Subject: Fix\nture"), article.FaultHeader, "malformed article headers"},
		"no Message-ID":             {replace(id, ""), article.FaultMessageID, "expected one Message-Id header"},
		"two Message-IDs":           {replace(id, id+id), article.FaultMessageID, "expected one Message-Id header"},
		"invalid Message-ID":        {replace(id, "Message-ID: <x.y>\r\n"), article.FaultMessageID, "invalid Message-ID header"},
		"blank after Message-ID":    {replace("Message-ID:", "Message-ID :"), article.FaultMessageID, "malformed article header name"},
		"no Path":                   {replace(path, ""), article.FaultPath, "expected one Path header"},
		"two Paths":                 {replace(path, path+path), article.FaultPath, "expected one Path header"},
		"invalid Path tail":         {replace("!not-for-mail", "!host.example"), article.FaultPath, "invalid Path tail"},
		"invalid Path identity":     {replace("source.example!", "a b!"), article.FaultPath, "invalid Path identity"},
		"blank after Path":          {replace("Path:", "Path :"), article.FaultPath, "malformed article header name"},
		"control byte in Path":      {replace("source.example!", "source\x01!"), article.FaultPath, "malformed article headers"},
		"a second Path with blank":  {replace(path, path+"Path : x\r\n"), article.FaultPath, "malformed article header name"},
		"no Path and no Message-ID": {strings.Replace(replace(path, ""), id, "", 1), article.FaultMessageID, "expected one Message-Id header"},
		"bad Date and bad Path":     {badDate(replace("!not-for-mail", "!host.example")), article.FaultPath, "invalid Date header"},
		"bad Date":                  {badDate(replace("", "")), article.FaultField, "invalid Date header"},
		"no Subject":                {replace("Subject: Fixture\r\n", ""), article.FaultField, "expected one Subject header"},
		"invalid Newsgroups":        {replace("local.test", "local..test"), article.FaultField, "invalid Newsgroups header"},
		"two Approved":              {string(transitHeaders("Approved: a@b\r\nApproved: a@b\r\n")), article.FaultField, "duplicate Approved header"},
		"blank in another name":     {string(transitHeaders("X A: v\r\n")), article.FaultField, "malformed article header name"},
		"control byte elsewhere":    {replace("Fixture", "Fix\x01ture"), article.FaultField, "malformed article headers"},
		"no colon":                  {string(transitHeaders("nonsense\r\n")), article.FaultField, "malformed article headers"},
		"folded Message-ID, Path": {badDate(strings.Replace(replace(id, "message-id:\r\n <header-bytes@example.net>\r\n"),
			path, "PATH: source.example!\r\n\tnot-for-mail\r\n", 1)), article.FaultField, "invalid Date header"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := article.Parse([]byte(test.raw))
			var parse *article.ParseError
			if !errors.As(err, &parse) {
				t.Fatalf("Parse = %v, want a ParseError", err)
			}
			if parse.Fault != test.fault || parse.Error() != test.text {
				t.Errorf("fault %d %q, want %d %q", parse.Fault, parse, test.fault, test.text)
			}
			wantID := "<header-bytes@example.net>"
			if test.fault == article.FaultHeader || test.fault == article.FaultMessageID {
				wantID = ""
			}
			if parse.MessageID != wantID {
				t.Errorf("Message-ID %q, want %q", parse.MessageID, wantID)
			}
		})
	}
}
