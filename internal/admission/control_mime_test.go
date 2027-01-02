package admission_test

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"mime/quotedprintable"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/counters"
)

// mimeList is a list with a line that quoted-printable breaks before " (Moderated)".
var mimeList = lines("de.announce\tNews of the hierarchy (Moderated)", "de.one\tFirst", "de.two\tSecond",
	"de.long\tA moderated group with a description that is so long that an encoder breaks it (Moderated)")

const mimeNames = "de.announce/m de.long/m de.one de.two"

func inBase64(text string) string {
	encoded, wrapped := base64.StdEncoding.EncodeToString([]byte(text)), ""
	for len(encoded) > 76 {
		wrapped, encoded = wrapped+encoded[:76]+"\r\n", encoded[76:]
	}
	return wrapped + encoded + "\r\n"
}

func inQuotedPrintable(t *testing.T, text string) string {
	t.Helper()
	var encoded bytes.Buffer
	w := quotedprintable.NewWriter(&encoded)
	if _, err := w.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return encoded.String()
}

// mimeSite carries the groups of mimeList. What is wrong with a reading shows in them.
func mimeSite(t *testing.T) *signedSite {
	t.Helper()
	s := newSignedSite(t, "de.one", "de.two", "de.announce", "de.long")
	for _, name := range []string{"de.announce", "de.long"} {
		if _, err := s.service.SetGroup([]string{name, "true"}, false); err != nil {
			t.Fatal(err)
		}
	}
	s.wantNames(mimeNames)
	return s
}

// takeMIME passes on a genuine checkgroups with the headers given, of which signs
// are signed, and returns the entry in the review list, or none.
func (s *signedSite) takeMIME(control string, headers []string, signs, body string) (waits admission.ListedControl, found bool) {
	s.t.Helper()
	s.checker.verdicts = append(s.checker.verdicts, signedAt(genuine, s.begin))
	s.acceptControl("<mime@example.net>", control, append(headers, "X-PGP-Sig: 1 Control"+signs), body)
	list, err := s.service.ListControls(s.t.Context(), nil)
	if err != nil {
		s.t.Fatal(err)
	}
	if list.Count == 0 {
		return waits, false
	}
	return list.Pending[0], true
}

// An encoded list whose MIME headers are not signed is never read as plain text
// without the operator, whatever became of the headers. It waits, and the list for
// review is the one that its author wrote.
func TestAListWithoutItsMIMEHeadersWaits(t *testing.T) {
	parts := func(first, encoding, list string) string {
		return lines("--b_1", "Content-Type: text/plain", "", first, "--b_1", "Content-Type: application/news-checkgroups", "Content-Transfer-Encoding: "+encoding, "") + list + lines("--b_1--")
	}
	const (
		named   = "Dear administrators,\r\nde.one is the main group.\r\nSee the list."
		mixed   = "Content-Type: multipart/mixed; boundary=b_1"
		ofType  = "Content-Type: application/news-checkgroups"
		plain   = "Content-Type: text/plain; charset=utf-8"
		inQP    = "Content-Transfer-Encoding: quoted-printable"
		in64    = "Content-Transfer-Encoding: base64"
		noType  = "the signature leaves out Content-Type, and the list in the parts of the body is another one"
		noQP    = "the signature leaves out Content-Transfer-Encoding, and read as quoted-printable it is another list"
		no64    = "the signature leaves out Content-Transfer-Encoding, and read as base64 it is another list"
		blankQP = "de.long\tA moderated group with a long description=20= \t\r\n(Moderated)\r\nde.announce\tA (Moderated)\r\nde.one\tB\r\nde.two\tC\r\n"
	)
	quoted := inQuotedPrintable(t, mimeList)
	for _, body := range []struct {
		name, text string
		sent       []string // Its headers as its author wrote them.
		why        string
	}{
		{"base64 part, a group in the text", parts(named, "base64", inBase64(mimeList)), []string{mixed}, noType},
		{"base64 part, no group in the text", parts("See the list.", "base64", inBase64(mimeList)), []string{mixed}, noType},
		{"quoted-printable part", parts("See the list.", "quoted-printable", quoted), []string{mixed}, noType},
		{"plain part, a group in the text", parts("de.other was removed.", "7bit", mimeList), []string{mixed}, noType},
		{"the first part has no header", strings.Replace(parts(named, "base64", inBase64(mimeList)), "Content-Type: text/plain\r\n", "", 1), []string{mixed}, noType},
		{"another field first, and folded", strings.Replace(parts(named, "base64", inBase64(mimeList)), "Content-Type: application", "X-Part: 1\r\n\tlist\r\nContent-Type:\r\n application", 1), []string{mixed}, noType},
		{"parts in parts", lines("--outer", "Content-Type: multipart/alternative; boundary=b", "", "--b", "Content-Type: text/plain", "", named, "--b--", "--outer", ofType, in64, "") + inBase64(mimeList) + lines("--outer--"),
			[]string{"Content-Type: multipart/mixed; boundary=outer"}, noType},
		{"blanks at the ends of lines", strings.NewReplacer("base64\r\n", "base64 \r\n", "\r\n\r\n", "\r\n \r\n").Replace(parts(named, "base64", inBase64(mimeList))), []string{mixed}, noType},
		{"quoted-printable", quoted, []string{ofType, inQP}, noQP},
		{"quoted-printable, blanks after a break", blankQP, []string{ofType, inQP}, noQP},
		{"base64", inBase64(mimeList), []string{ofType, in64}, no64},
	} {
		s := mimeSite(t) // One for all, since nothing changes it.
		for _, change := range []struct {
			name    string
			headers []string
		}{
			{"taken away", nil},
			{"replaced", []string{"MIME-Version: 1.0", plain, "Content-Transfer-Encoding: 8bit"}},
			{"another type", []string{"Content-Type: multipart/alternative; boundary=b_1"}},
			{"another boundary", []string{"Content-Type: multipart/mixed; boundary=other"}},
			{"no boundary", []string{"Content-Type: multipart/mixed"}},
			{"repeated, the wrong one first", append([]string{plain}, body.sent[0])},
			{"an encoding that there is not", []string{ofType, "Content-Transfer-Encoding: x"}},
		} {
			t.Run(body.name+"/"+change.name, func(t *testing.T) {
				waits, found := s.takeMIME("checkgroups de #5", change.headers, "", body.text)
				s.wantNames(mimeNames)
				if !found || !strings.Contains(waits.Signature.Reason, "but not applied: "+body.why) {
					t.Fatalf("want it to wait since %s; waits is %v: %+v", body.why, found, waits)
				}
				s.wantTheListOfTheAuthor(waits)
			})
		}
		// As its author sent it, and with a header that somebody wrote anew.
		for _, headers := range [][]string{body.sent, {ofType, inQP}} {
			waits, found := s.takeMIME("checkgroups de #5", headers, "", body.text)
			s.wantNames(mimeNames)
			if !found || !strings.Contains(waits.Signature.Reason, "but not applied: the signature leaves out ") {
				t.Fatalf("%s with %q: waits is %v: %+v", body.name, headers, found, waits)
			}
			s.wantTheListOfTheAuthor(waits)
		}
	}
}

// wantTheListOfTheAuthor checks that a pending list would change nothing in a
// mimeSite, and takes it off the review list.
func (s *signedSite) wantTheListOfTheAuthor(waits admission.ListedControl) {
	s.t.Helper()
	if got := s.compare(waits.MessageID).Differences; len(got.Add)+len(got.Remove)+len(got.Moderate) != 0 {
		s.t.Errorf("the list for review is not the one of the author: %+v", got)
	}
	s.review(waits.MessageID, false)
}

// The same through the parser of articles, with headers that are folded or repeated.
func TestAFoldedOrRepeatedMIMEHeader(t *testing.T) {
	const mixed = "Content-Type: multipart/mixed;\r\n boundary=\"b\"\r\n"
	list := lines("--b", "Content-Type: application/news-checkgroups", "") + mimeList + lines("--b--")
	hidden := strings.Replace(list, "--b\r\n", "--b\r\nContent-Type: text/plain\r\n\r\nde.other goes.\r\n--b\r\n", 1)
	for _, test := range []struct {
		name, headers, body string
		waits               bool
	}{
		{"folded", mixed, list, false},
		{"repeated", "Content-Type: text/plain;\r\n\tcharset=utf-8\r\n" + mixed, list, false},
		{"folded, a group in the text", mixed, hidden, true},
		{"repeated, a group in the text", "content-type: text/plain;\r\n\tcharset=utf-8\r\n" + mixed, hidden, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := newSignedSite(t, "de.gone")
			s.checker.verdicts = append(s.checker.verdicts, signedAt(genuine, s.begin))
			raw := []byte("Path: a\r\nFrom: a@example.net\r\nNewsgroups: de.gone\r\nSubject: cmsg checkgroups de\r\nDate: Mon, 14 Dec 2026 06:00:00 +0000\r\n" +
				"Message-ID: <mime@example.net>\r\nControl: checkgroups de\r\nX-PGP-Sig: 1 Control\r\n" + test.headers + "\r\n" + test.body)
			parsed, err := article.Parse(raw)
			if err != nil {
				t.Fatal(err)
			}
			s.service.Finish(t.Context(), admission.Article{Parsed: parsed, Raw: raw}, admission.Committed{Result: counters.TransferAccepted})
			if test.waits {
				s.wantNames("de.gone")
			} else {
				s.wantNames(mimeNames)
			}
			if waits := !strings.HasPrefix(s.list(), "pending: 0 "); waits != test.waits {
				t.Errorf("list:\n%s", s.list())
			}
		})
	}
}

// Without a scope in Control, the scope is that of the list that is shown, not one
// made of words of the text. The message is not lost if the plain text has no scope.
func TestAHiddenListHasItsOwnScope(t *testing.T) {
	for name, body := range map[string]string{
		"base64": inBase64(mimeList),
		"parts":  lines("--b", "", "Dear administrators,", "de.one is the main group.", "--b", "Content-Type: application/news-checkgroups", "Content-Transfer-Encoding: base64", "") + inBase64(mimeList) + lines("--b--"),
	} {
		t.Run(name, func(t *testing.T) {
			s := mimeSite(t)
			waits, found := s.takeMIME("checkgroups", nil, "", body)
			if !found || waits.Scope != "de" {
				t.Errorf("waits is %v: %+v", found, waits)
			}
			if names := s.checker.names[0]; names.Scope.String() != "de" || len(names.Groups) != 4 {
				t.Errorf("the key was asked for %+v", names)
			}
			s.wantNames(mimeNames)
		})
	}
}

// Parts in which gonn finds no list that it can read leave a doubt.
func TestPartsWithoutAListWait(t *testing.T) {
	const ofType = "Content-Type: application/news-checkgroups"
	many := ""
	for i := range 6 {
		many += lines(fmt.Sprintf("--b%d", i), "Content-Type: text/plain", "")
	}
	for _, test := range []struct{ name, body, why string }{
		{"only text", lines("--b", "Content-Type: text/plain", "") + mimeList + lines("--b--"), "the body has parts, but gonn finds no list in them"},
		{"no headers", lines("--b", "", "Text", "--b", "") + mimeList + lines("--b--"), "the body has parts, but gonn finds no list in them"},
		{"damaged base64", lines("--b", "Content-Type: text/plain", "", "de.one", "--b", ofType, "Content-Transfer-Encoding: base64", "", "!!", "--b--"), "the body has parts, but gonn finds no list in them"},
		{"many boundaries", many + mimeList, "the body has parts with too many different boundaries"},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := mimeSite(t)
			waits, found := s.takeMIME("checkgroups de", nil, "", test.body)
			if !found || !strings.Contains(waits.Signature.Reason, "but not applied: the signature leaves out Content-Type, and "+test.why) {
				t.Errorf("waits is %v: %+v", found, waits)
			}
			s.wantNames(mimeNames)
		})
	}
}

// A list that says the same however it is read takes effect by itself. So does one
// whose headers are signed.
func TestAListThatIsReadTheSameTakesEffect(t *testing.T) {
	const (
		mixed  = "Content-Type: multipart/mixed; boundary=b"
		ofType = "Content-Type: application/news-checkgroups"
		inQP   = "Content-Transfer-Encoding: quoted-printable"
	)
	plainParts := lines("--b", ofType, "") + mimeList + lines("--b--")
	quoted := inQuotedPrintable(t, mimeList)
	for _, test := range []struct {
		name    string
		headers []string
		signs   string
		body    string
	}{
		{"no header", nil, "", mimeList},
		{"another charset", []string{"Content-Type: text/plain; charset=utf-16", "Content-Transfer-Encoding: binary"}, "", mimeList},
		{"two types", []string{"Content-Type: text/plain", ofType}, "", mimeList},
		{"plain parts", []string{mixed}, "", plainParts},
		{"plain parts without the header", nil, "", plainParts},
		{"signed parts", []string{mixed}, ",Content-Type", lines("--b", ofType, "Content-Transfer-Encoding: base64", "") + inBase64(mimeList) + lines("--b--")},
		{"signed encoding", []string{ofType, inQP}, ",Content-Type,Content-Transfer-Encoding", quoted},
		{"= in the text", nil, "", lines("=====", "= = =", "=== Groups ===", "a = b") + mimeList + lines("See https://example.org/?a=de&b=c0", "=", "Regards")},
		{"= in a description", nil, "", strings.Replace(mimeList, "First", "First =41 ==", 1)},
		{"dashes", nil, "", lines("-----", "-------") + mimeList + lines("-- ", "Content- is no header here", "--", "admin")},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := newSignedSite(t, "de.gone")
			if waits, found := s.takeMIME("checkgroups de #5", test.headers, test.signs, test.body); found {
				t.Errorf("it waits: %+v", waits)
			}
			s.wantNames(mimeNames)
		})
	}
}

// Plain text is not decoded, also if a signed header says that it is encoded. So a
// list in it waits.
func TestASignedEncodingOfPlainTextWaits(t *testing.T) {
	s := mimeSite(t)
	waits, found := s.takeMIME("checkgroups de", []string{"Content-Type: text/plain", "Content-Transfer-Encoding: Quoted-Printable"},
		",Content-Type,Content-Transfer-Encoding", inQuotedPrintable(t, mimeList))
	if !found || !strings.Contains(waits.Signature.Reason, "Content-Type does not say that the body is a list, and read as quoted-printable it is another list") {
		t.Errorf("waits is %v: %+v", found, waits)
	}
	s.wantNames(mimeNames)
}

// The real lists take effect, also with the headers that a server or a program on the
// way may add.
func TestRealListsAreNotInDoubt(t *testing.T) {
	for _, name := range []string{"de-checkgroups", "us-checkgroups"} {
		data, err := os.ReadFile(filepath.Join("..", "pgpcontrol", "testdata", name+".article"))
		if err != nil {
			t.Fatal(err)
		}
		for _, added := range []string{"", "MIME-Version: 1.0\nContent-Type: text/plain;\n\tcharset=UTF-8\nContent-Transfer-Encoding: 8bit\n"} {
			s := newSignedSite(t)
			s.checker.verdicts = append(s.checker.verdicts, signedAt(genuine, s.begin))
			raw := []byte(strings.ReplaceAll(added+string(data), "\n", "\r\n"))
			parsed, err := article.Parse(raw)
			if err != nil {
				t.Fatal(err)
			}
			s.service.Finish(t.Context(), admission.Article{Parsed: parsed, Raw: raw}, admission.Committed{Result: counters.TransferAccepted})
			if list := s.list(); !strings.HasPrefix(list, "pending: 0 ") || len(s.service.Groups().Entries()) < 20 {
				t.Errorf("%s with %q: %d groups, %.500s", name, added, len(s.service.Groups().Entries()), list)
			}
		}
	}
}

// A stranger can write a signature header over a body that is made to be slow.
func TestAHiddenListIsLookedForInShortTime(t *testing.T) {
	var many strings.Builder
	for i := range 100_000 {
		fmt.Fprintf(&many, "--b%d\r\nContent-X: 1\r\n", i)
	}
	for name, body := range map[string]string{
		"boundaries": many.String(), "one boundary": strings.Repeat("--b\r\nContent-X: 1\r\n\r\n", 100_000),
		"breaks": strings.Repeat("a=\r\n", 500_000), "base64": strings.Repeat("aaaa\r\n", 300_000), "header": "--b\r\n" + strings.Repeat("a:\r\n", 500_000),
	} {
		s := mimeSite(t)
		began := time.Now()
		s.takeMIME("checkgroups de", nil, "", mimeList+body)
		if took := time.Since(began); took > 5*time.Second {
			t.Errorf("%s took %s", name, took)
		}
	}
}

// The signature does not cover blanks at the ends of lines. Added to the empty line below
// the header of a part, one would make its list a part of that header, up to the next
// empty line.
func TestABlankAtTheEndOfALineChangesNoSignedList(t *testing.T) {
	const signed = ",Content-Type,Content-Transfer-Encoding"
	list := func(separator string) string {
		return lines("--b", "Content-Type: application/news-checkgroups", separator, "de.announce News: read this (Moderated)", "de.one Talk: everything",
			"", "de.two\tSecond", "de.long\tA text (Moderated)", "--b--")
	}
	ordinary := func(separator string) string {
		return lines("--b", "Content-Type: application/news-checkgroups", separator, "de.announce\tNews (Moderated)", "de.one\tFirst", "de.two\tSecond", "de.long\tA text (Moderated)", "--b--")
	}
	for name, body := range map[string]func(separator string) string{"with an empty line": list, "ordinary": ordinary} {
		for _, separator := range []string{"", " ", "\t"} {
			s := mimeSite(t)
			if waits, found := s.takeMIME("checkgroups de #5", []string{"Content-Type: multipart/mixed; boundary=b"}, signed, body(separator)); found {
				t.Errorf("%s, %q: waits: %s", name, separator, waits.Signature.Reason)
			}
			s.wantNames(mimeNames)
			for _, group := range s.service.Groups().Entries() {
				if group.Description == "" {
					t.Errorf("%s, %q: %s has no description, so the list was not applied", name, separator, group.Name)
				}
			}
		}
	}
}
