package admission_test

import (
	"encoding/base64"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/articletext"
	"github.com/isotopp/gonn/internal/counters"
)

func asJSON(t *testing.T, value any) string {
	t.Helper()
	text, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// The list, the look at one message and the details say the same of a message, with
// what approving it does to the catalogue as it is then.
func TestControlsSayWhatApprovingDoes(t *testing.T) {
	s, _ := newCheckedSite(t, unsigned, unsigned, unsigned, unsigned, unsigned)
	s.carry("local.b")
	if _, err := s.service.SetGroup([]string{"local.c", "true", "Old text", "plain"}, true); err != nil {
		t.Fatal(err)
	}
	const c = `{"name":"local.c","moderated":true,"submission":"plain","description":"Old text"}`
	want := map[string]string{
		"newgroup local.a moderated": `{"kind":"add","after":{"name":"local.a","moderated":true,"submission":"wrapped","description":"About a"}}`,
		"rmgroup local.b":            `{"kind":"remove","before":{"name":"local.b","moderated":false}}`,
		// It stays moderated, so it keeps the form of its mail.
		"newgroup local.c moderated": `{"kind":"change","before":` + c + `,"after":` + strings.Replace(c, "Old", "New", 1) + `}`,
		"rmgroup local.c":            `{"kind":"remove","before":` + c + `}`,
		"checkgroups local":          "null",
	}
	s.acceptControl("<1@example.net>", "newgroup local.a moderated", nil, lines("For your newsgroups file:", "local.a\tAbout a (Moderated)"))
	s.acceptControl("<2@example.net>", "rmgroup local.b", nil, "")
	s.acceptControl("<3@example.net>", "newgroup local.c moderated", nil, lines("For your newsgroups file:", "local.c\tNew text (Moderated)"))
	s.acceptControl("<4@example.net>", "rmgroup local.c", nil, "")
	s.acceptControl("<5@example.net>", "checkgroups local", nil, "local.b\tAbout b\r\nlocal.d\tAbout d\r\n")

	check := func() {
		t.Helper()
		list, err := s.service.ListControls(t.Context(), nil)
		if err != nil || len(list.Pending) != len(want) {
			t.Fatalf("%d are listed, %v; want %d", len(list.Pending), err, len(want))
		}
		for _, listed := range list.Pending {
			name := listed.Command + " " + listed.Scope
			if listed.Moderated {
				name += " moderated"
			}
			if got := asJSON(t, listed.Effect); got != want[name] {
				t.Errorf("%s: %s; want %s", name, got, want[name])
			}
			if listed.Sender != "Hierarchy Admin <admin@example.net>" || listed.Posted == nil || listed.Received == nil || listed.Signed != nil {
				t.Errorf("%s: %+v", name, listed)
			}
			found, err := s.service.FindControl(t.Context(), []string{listed.MessageID})
			if err != nil || asJSON(t, found.Message) != asJSON(t, listed) {
				t.Errorf("found %s, %v; want %s", asJSON(t, found), err, asJSON(t, listed))
			}
			details, err := s.service.ShowControl(t.Context(), []string{listed.MessageID})
			if err != nil || !reflect.DeepEqual(details.Message, listed) || details.Article != nil || details.ArticleError == "" {
				t.Errorf("details %+v, %v; want those of %+v", details, err, listed)
			}
			if listed.Command == "checkgroups" {
				if got := *details.Checkgroups; got != (admission.CheckgroupsSummary{Listed: 2, Add: 1, Remove: 1, Describe: 1}) {
					t.Errorf("the checkgroups changes %+v", got)
				}
			} else if details.Checkgroups != nil {
				t.Errorf("%s has %+v", name, details.Checkgroups)
			}
		}
	}
	check()

	// The answer follows the catalogue.
	if _, err := s.service.SetGroup([]string{"local.a", "true", "About a"}, true); err != nil {
		t.Fatal(err)
	}
	// The newgroup for local.a went, since it is unsigned and its group is there now.
	delete(want, "newgroup local.a moderated")
	if _, err := s.service.DescribeGroup([]string{"local.c", "New text"}); err != nil {
		t.Fatal(err)
	}
	after := strings.Replace(c, "Old", "New", 1)
	want["newgroup local.c moderated"] = `{"kind":"none","before":` + after + `,"after":` + after + `}`
	want["rmgroup local.c"] = `{"kind":"remove","before":` + after + `}`
	list, err := s.service.ListControls(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, listed := range list.Pending {
		if listed.Command == "checkgroups" {
			continue
		}
		name := strings.TrimSpace(listed.Command + " " + listed.Scope + map[bool]string{true: " moderated"}[listed.Moderated])
		if got := asJSON(t, listed.Effect); got != want[name] {
			t.Errorf("%s: %s; want %s", name, got, want[name])
		}
	}

	if found, err := s.service.FindControl(t.Context(), []string{"<none@example.net>"}); err != nil || asJSON(t, found) != `{"message":null}` {
		t.Errorf("no such message: %+v, %v", found, err)
	}
	if _, err := s.service.ShowControl(t.Context(), []string{"<none@example.net>"}); err == nil || err.Error() != `no pending group control message "<none@example.net>"` {
		t.Errorf("no such message: %v", err)
	}
}

// invisible reports whether a text has something that acts without being seen.
func invisible(text string) bool {
	return strings.ContainsFunc(text, func(r rune) bool {
		return r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == '\u200B' || r == '\u2028')
	})
}

// A stranger wrote the sender, the description, the header and the body.
func TestAHostileControlMessage(t *testing.T) {
	s := newTransferSite(t)
	const id = "<h'$boom&'@x.example>"
	const from = "\u202Eenineg\u202C \x1b[31m <script>boom()</script> <a@example.net>"
	encoded := base64.StdEncoding.EncodeToString([]byte("For your newsgroups file:\r\nlocal.test\t\u202Eevil\u202C <img src=x onerror=boom()>\r\n" +
		"\x00\x1b]0;title\x07\u2066hidden\u200B\r\n" + strings.Repeat("x", 5000) + "\r\nsignature: good signature\r\n"))
	raw := strings.Replace(transferArticle(transferGroup, id, s.date("Date", 0)+
		"Control: newgroup "+transferGroup+" moderated\r\nSender: =?UTF-8?B?"+base64.StdEncoding.EncodeToString([]byte(from))+"?= <b@example.net>\r\n"+
		"MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\nX-Long: "+strings.Repeat("y ", 900)+"\r\n"),
		"\r\n\r\nbody", "\r\n\r\n"+encoded, 1)
	if got, err := s.fileRaw(id, raw); got != counters.TransferAccepted {
		t.Fatalf("%v, %v", got, err)
	}
	details, err := s.service.ShowControl(t.Context(), []string{id})
	if err != nil || details.Article == nil {
		t.Fatalf("%+v, %v", details, err)
	}
	if sender := details.Message.Sender; invisible(sender) || strings.Contains(sender, "\n") || !strings.Contains(sender, "<script>") {
		t.Errorf("sender %q", sender)
	}
	text := details.Article.Text
	for _, want := range []string{"<img src=x onerror=boom()>", "[U+202E]evil[U+202C]", "\n]0;title[U+2066]hidden[U+200B]\n", " [4000 more characters]\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in %.500q", want, text)
		}
	}
	if invisible(text) || !details.Article.Cut || len(text) > 3000 {
		t.Errorf("%d bytes, cut %v: %.500q", len(text), details.Article.Cut, text)
	}
	for _, header := range details.Article.Headers {
		if invisible(header.Name+header.Value) || strings.ContainsAny(header.Value, "\r\n") || utf8.RuneCountInString(header.Value) > 1100 {
			t.Errorf("header %+v", header)
		}
	}
	// The terminal gets nothing that it would act on, either.
	if invisible(details.Text()) {
		t.Errorf("text %.900q", details.Text())
	}
}

// The part with the group is an attachment for others, and the point of the message.
func TestTheTextOfAControlMessage(t *testing.T) {
	s := newTransferSite(t)
	const id = "<parts@x.example>"
	raw := strings.Replace(transferArticle(transferGroup, id, s.date("Date", 0)+"Control: newgroup "+transferGroup+"\r\n"+
		"MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=b\r\n"), "\r\n\r\nbody\r\n", "\r\n\r\n"+lines(
		"--b", "", "The vote passed.", "> A quotation", "--b", "Content-Type: application/news-groupinfo", "Content-Transfer-Encoding: base64", "",
		base64.StdEncoding.EncodeToString([]byte("For your newsgroups file:\r\n"+transferGroup+"\tGr\u00fc\u00dfe\r\n")),
		"--b", "Content-Type: application/x-boom; name=a.exe", "", "MZ", "--b--"), 1)
	if got, err := s.fileRaw(id, raw); got != counters.TransferAccepted {
		t.Fatalf("%v, %v", got, err)
	}
	details, err := s.service.ShowControl(t.Context(), []string{id})
	if err != nil || details.Article == nil {
		t.Fatalf("%+v, %v", details, err)
	}
	const want = "The vote passed.\n> A quotation\nFor your newsgroups file:\n" + transferGroup + "\tGr\u00fc\u00dfe\n[attachment \"a.exe\", application/x-boom, 2 bytes]"
	if details.Article.Text != want || details.Article.Cut {
		t.Errorf("%q, cut %v; want %q", details.Article.Text, details.Article.Cut, want)
	}
	if !reflect.DeepEqual(details.Article.Headers[1], articletext.Header{Name: "From", Value: "Poster <poster@example.net>"}) {
		t.Errorf("headers %+v", details.Article.Headers)
	}
	if got := details.Text(); !strings.HasPrefix(got, "message: "+id+"\ncommand: newgroup local.test\nsignature: not checked\nsender: Poster <poster@example.net>\n"+
		"date: 2026-12-15T12:00:00Z\nreceived: 2026-12-15T12:00:00Z\n"+
		"approving it: changes local.test, unmoderated to local.test, unmoderated, Gr\u00fc\u00dfe\n\nPath: ") {
		t.Errorf("text:\n%s", got)
	}
}
