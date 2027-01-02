package admission_test

import (
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/groups"
)

// acceptControl finishes an accepted control message with the extra
// headers ("Name: value" lines) and the body given.
func (s *reviewSite) acceptControl(id, control string, headerLines []string, body string) {
	s.t.Helper()
	headers := textproto.MIMEHeader{"Control": {control}, "From": {"Hierarchy Admin <admin@example.net>"}}
	raw := "Message-ID: " + id + "\r\nControl: " + control + "\r\n"
	for _, line := range headerLines {
		name, value, _ := strings.Cut(line, ": ")
		headers.Add(name, value)
		raw += line + "\r\n"
	}
	parsed := article.Parsed{MessageID: id, Headers: headers, PostedAt: s.clock()}
	s.service.Finish(s.t.Context(), admission.Article{Parsed: parsed, Raw: []byte(raw + "\r\n" + body)},
		admission.Committed{Result: counters.TransferAccepted})
	s.advance(time.Second)
}

func lines(text ...string) string {
	return strings.Join(text, "\r\n") + "\r\n"
}

// A newgroup's description comes from its application/news-groupinfo
// entity, as the whole body or inside multipart/mixed, transfer encoding
// undone, else from the line after "For your newsgroups file:" (RFC 5537
// §5.2.1 and §4.2). It is used only when the line names the Control
// header's group, its " (Moderated)" flag agrees, and it passes the
// character rules; otherwise it is dropped with a log line. Either way
// the newgroup is listed with the description it keeps, and approving it
// creates the group with that description.
func TestNewgroupDescriptionFromBody(t *testing.T) {
	const multipart = "Content-Type: multipart/mixed; boundary=\"nxtprt\""
	for _, test := range []struct {
		name    string
		control string
		headers []string
		body    string
		want    string
		dropped bool
	}{
		{"whole body", "newgroup local.test", []string{"Content-Type: application/news-groupinfo; charset=us-ascii"},
			lines("For your newsgroups file:", "local.test\tA test group"), "A test group", false},
		{"whole body without the tag", "newgroup local.test", []string{"Content-Type: application/news-groupinfo"},
			lines("local.test\t\tA test group"), "A test group", false},
		{"inside multipart/mixed", "newgroup local.test moderated", []string{"MIME-Version: 1.0", multipart},
			lines("This is a MIME control message.", "--nxtprt", "Content-Type: application/news-groupinfo; charset=us-ascii", "",
				"For your newsgroups file:", "local.test\tAbout the local.* groups (Moderated)", "",
				"--nxtprt", "Content-Type: text/plain; charset=us-ascii", "", "For your newsgroups file:",
				"local.test\tNot this one (Moderated)", "--nxtprt--"), "About the local.* groups", false},
		{"base64 part", "newgroup local.test", []string{multipart},
			lines("--nxtprt", "Content-Type: application/news-groupinfo", "Content-Transfer-Encoding: base64", "",
				"bG9jYWwudGVzdAlDYWbpIGdyb3VwDQo=", "--nxtprt--"), "Caf\xe9 group", false},
		{"legacy line", "newgroup local.test", nil,
			lines("Please create local.test.", "", "For your newsgroups file:", "local.test\tA test group", "", "Thanks."),
			"A test group", false},
		{"legacy line, 8-bit", "newgroup local.test moderated", []string{"Content-Type: text/plain; charset=iso-8859-1"},
			lines("For your newsgroups file:", "local.test\tGr\xfc\xdfe (Moderated)"), "Gr\xfc\xdfe", false},
		{"none", "newgroup local.test", nil, lines("Please create local.test."), "", false},
		{"no body", "newgroup local.test", nil, "", "", false},
		{"mismatched name", "newgroup local.test", []string{"Content-Type: application/news-groupinfo"},
			lines("For your newsgroups file:", "local.other\tAnother group"), "", true},
		{"flag missing", "newgroup local.test moderated", nil,
			lines("For your newsgroups file:", "local.test\tA test group"), "", true},
		{"flag unwanted", "newgroup local.test", nil,
			lines("For your newsgroups file:", "local.test\tA test group (Moderated)"), "", true},
		{"invalid characters", "newgroup local.test", nil,
			lines("For your newsgroups file:", "local.test\tA (Moderated) group"), "", true},
		{"too long", "newgroup local.test", nil,
			lines("For your newsgroups file:", "local.test\t"+strings.Repeat("x", 513)), "", true},
		{"entity without the line", "newgroup local.test", []string{multipart},
			lines("--nxtprt", "Content-Type: application/news-groupinfo", "", "", "--nxtprt",
				"Content-Type: text/plain", "", "For your newsgroups file:", "local.test\tNot from here", "--nxtprt--"), "", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			logged := captureLog(t)
			s := newReviewSite(t, 10)
			s.acceptControl("<ng@example.net>", test.control, test.headers, test.body)
			moderated := strings.HasSuffix(test.control, " moderated")
			want := "pending: 1 of at most 10\n<ng@example.net>\t" + test.control + "\tnot checked"
			if test.want != "" {
				want += "\t" + test.want
			}
			if got := s.list(); got != want+"\n" {
				t.Errorf("list = %q, want %q", got, want+"\n")
			}
			if got := logged.count("newgroup description not used"); got != map[bool]int{true: 1}[test.dropped] {
				t.Errorf("logged %d drops, want dropped %v:\n%s", got, test.dropped, logged.data.String())
			}
			if _, err := s.service.ReviewControl(t.Context(), []string{"<ng@example.net>"}, true); err != nil {
				t.Fatal(err)
			}
			if got := s.lookup("local.test"); got != (groups.Group{Name: "local.test", Moderated: moderated, Description: test.want}) {
				t.Errorf("after the approval local.test = %+v", got)
			}
		})
	}
}

// A newgroup for a carried group with the same moderation is listed when
// it brings a different description, and approving it sets the
// description (RFC 5537 §5.2.1). One that brings the same description or
// none is not listed. One that changes the moderation without a
// description keeps the old one.
func TestNewgroupDescriptionForCarriedGroup(t *testing.T) {
	s := newReviewSite(t, 10)
	if _, err := s.service.SetGroup([]string{"local.test", "false", "The old text"}, true); err != nil {
		t.Fatal(err)
	}
	legacy := func(description string) string {
		return lines("For your newsgroups file:", "local.test\t"+description)
	}
	s.acceptControl("<same@example.net>", "newgroup local.test", nil, legacy("The old text"))
	s.acceptControl("<none@example.net>", "newgroup local.test", nil, "No description.\r\n")
	if got := s.list(); got != "pending: 0 of at most 10\n" {
		t.Fatalf("list = %q, want nothing pending", got)
	}
	s.acceptControl("<new@example.net>", "newgroup local.test", nil, legacy("The new text"))
	if got, want := s.list(), "pending: 1 of at most 10\n<new@example.net>\tnewgroup local.test\tnot checked\tThe new text\n"; got != want {
		t.Fatalf("list = %q, want %q", got, want)
	}
	if _, err := s.service.ReviewControl(t.Context(), []string{"<new@example.net>"}, true); err != nil {
		t.Fatal(err)
	}
	if got := s.lookup("local.test"); got != (groups.Group{Name: "local.test", Description: "The new text"}) {
		t.Fatalf("after the approval local.test = %+v", got)
	}
	s.acceptControl("<mod@example.net>", "newgroup local.test moderated", nil, "")
	if _, err := s.service.ReviewControl(t.Context(), []string{"<mod@example.net>"}, true); err != nil {
		t.Fatal(err)
	}
	if got := s.lookup("local.test"); got != (groups.Group{Name: "local.test", Moderated: true, Description: "The new text"}) {
		t.Fatalf("after the moderation local.test = %+v", got)
	}
}

// A checkgroups' descriptions reach its script: on the add line of a new
// group, after its flag, and as a describe line for a carried group whose
// description differs, after a moderate line for the same group. An
// unchanged description, and a listed group without one, change nothing. An invalid description is dropped with a
// log line, and its group is still added (RFC 5537 §5.2.3).
func TestCheckgroupsDescriptionsInScript(t *testing.T) {
	logged := captureLog(t)
	s := newReviewSite(t, 10)
	for _, group := range [][]string{
		{"local.changed", "false", "The old text"}, {"local.same", "false", "The same text"},
		{"local.undescribed", "false", "Kept"}, {"local.first", "false"},
	} {
		if _, err := s.service.SetGroup(group, true); err != nil {
			t.Fatal(err)
		}
	}
	s.acceptControl("<cg@example.net>", "checkgroups local #7", nil, lines(
		"local.changed\tThe new text",
		"local.same\tThe same text",
		"local.undescribed",
		"local.first\tModerated at last (Moderated)",
		"local.new\tmoderated by nobody",
		"local.newmod\tA moderated group (Moderated)",
		"local.bad\tA \x01 control character",
	))
	script := s.script("<cg@example.net>")
	for _, want := range []string{
		"# Changes: 3 to add, 0 to remove, 1 to re-moderate, 2 to describe\n",
		"<<'EOF'\nadd local.bad\nadd local.new unmoderated moderated by nobody\n" +
			"add local.newmod moderated A moderated group\nmoderate local.first true\n" +
			"describe local.changed The new text\ndescribe local.first Moderated at last\nEOF\n",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script lacks %q:\n%s", want, script)
		}
	}
	if got := logged.count("checkgroups descriptions not used"); got != 1 {
		t.Errorf("logged %d drops, want 1:\n%s", got, logged.data.String())
	}
	// The lines apply as they stand.
	_, heredoc, _ := strings.Cut(script, "<<'EOF'\n")
	heredoc, _, _ = strings.Cut(heredoc, "EOF\n")
	if _, err := s.service.ApplyGroups([]string{heredoc}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []groups.Group{
		{Name: "local.changed", Description: "The new text"}, {Name: "local.same", Description: "The same text"},
		{Name: "local.undescribed", Description: "Kept"}, {Name: "local.first", Moderated: true, Description: "Moderated at last"},
		{Name: "local.new", Description: "moderated by nobody"}, {Name: "local.newmod", Moderated: true, Description: "A moderated group"},
		{Name: "local.bad"},
	} {
		if got := s.lookup(want.Name); got != want {
			t.Errorf("after the script %s = %+v, want %+v", want.Name, got, want)
		}
	}
}

// A checkgroups body that is an application/news-checkgroups entity, as
// the whole body or inside multipart/mixed, is decoded (RFC 5537 §4.3 and
// §5.2.3); other parts are not read as group lines. A multipart/mixed body
// without one is not listed.
func TestCheckgroupsMIMEBody(t *testing.T) {
	s := newReviewSite(t, 10)
	s.acceptControl("<whole@example.net>", "checkgroups comp", []string{
		"Content-Type: application/news-checkgroups; charset=us-ascii", "Content-Transfer-Encoding: quoted-printable"},
		lines("comp.a\tThe letter =", "A"))
	s.acceptControl("<mixed@example.net>", "checkgroups news", []string{"Content-Type: multipart/mixed; boundary=b"},
		lines("Preamble.", "--b", "Content-Type: text/plain", "", "news.text\tNot a group line", "--b",
			"Content-Type: application/news-checkgroups", "Content-Transfer-Encoding: base64", "",
			"bmV3cy5hCVRoZSBsZXR0ZXIgQQ0K", "--b--"))
	s.acceptControl("<none@example.net>", "checkgroups misc", []string{"Content-Type: multipart/mixed; boundary=b"},
		lines("--b", "Content-Type: text/plain", "", "misc.a\tA", "--b--"))
	if got := s.list(); strings.Contains(got, "<none@example.net>") {
		t.Errorf("a multipart body without the entity is listed: %q", got)
	}
	if script := s.script("<whole@example.net>"); !strings.Contains(script, "<<'EOF'\nadd comp.a unmoderated The letter A\nEOF\n") {
		t.Errorf("whole-body script:\n%s", script)
	}
	script := s.script("<mixed@example.net>")
	if !strings.Contains(script, "<<'EOF'\nadd news.a unmoderated The letter A\nEOF\n") || !strings.Contains(script, "# Skipped lines: 0 ") {
		t.Errorf("multipart script:\n%s", script)
	}
}

// A malformed Content-Type that is not multipart does not hide a
// checkgroups: its body is read whole, and decoded if the type is still
// application/news-checkgroups.
func TestCheckgroupsMalformedContentType(t *testing.T) {
	s := newReviewSite(t, 10)
	s.acceptControl("<plain@example.net>", "checkgroups comp", []string{"Content-Type: text/plain; charset"}, lines("comp.a\tA"))
	s.acceptControl("<entity@example.net>", "checkgroups news", []string{
		"Content-Type: application/news-checkgroups; charset", "Content-Transfer-Encoding: base64"},
		lines("bmV3cy5hCVRoZSBsZXR0ZXIgQQ0K"))
	for id, want := range map[string]string{
		"<plain@example.net>": "add comp.a unmoderated A\n", "<entity@example.net>": "add news.a unmoderated The letter A\n",
	} {
		if script := s.script(id); !strings.Contains(script, want) {
			t.Errorf("script of %s:\n%s", id, script)
		}
	}
}

// A checkgroups that cannot be read is not listed, and is logged with its
// Message-ID and the reason.
func TestUnreadableCheckgroupsIsLogged(t *testing.T) {
	for name, test := range map[string]struct {
		control string
		headers []string
		reason  string
	}{
		"no boundary":       {"checkgroups comp", []string{"Content-Type: multipart/mixed; boundary"}, "invalid media parameter"},
		"no entity":         {"checkgroups comp", []string{"Content-Type: multipart/mixed; boundary=$b"}, "holds no such entity"},
		"unknown encoding":  {"checkgroups comp", []string{"Content-Type: application/news-checkgroups", "Content-Transfer-Encoding: x-uuencode"}, "x-uuencode"},
		"malformed serial":  {"checkgroups comp #x", nil, "invalid checkgroups serial number"},
		"no scope to judge": {"checkgroups", nil, "includes no hierarchy"},
	} {
		t.Run(name, func(t *testing.T) {
			logged := captureLog(t)
			s := newReviewSite(t, 10)
			s.acceptControl("<bad@example.net>", test.control, test.headers, lines("--$b", "Content-Type: text/plain", "", "$x", "--$b--"))
			if got := s.list(); got != "pending: 0 of at most 10\n" {
				t.Errorf("list = %q", got)
			}
			if logged.count("checkgroups not read") != 1 || logged.count("message-id=<bad@example.net>") != 1 || logged.count(test.reason) != 1 {
				t.Errorf("want one log line with the Message-ID and %q, got:\n%s", test.reason, logged.data.String())
			}
		})
	}
}

// A serial of any length is listed and compared as a number, and a later
// checkgroups without a serial does not replace one with a serial (RFC
// 5537 §5.2.3).
func TestCheckgroupsHugeSerial(t *testing.T) {
	s := newReviewSite(t, 10)
	const huge = "123456789012345678901234567890"
	s.acceptControl("<huge@example.net>", "checkgroups comp #"+huge, nil, lines("comp.a\tA"))
	s.acceptControl("<smaller@example.net>", "checkgroups comp #99999999999999999999", nil, lines("comp.a\tA"))
	s.acceptControl("<unnumbered@example.net>", "checkgroups comp", nil, lines("comp.a\tA"))
	if got, want := s.list(), "pending: 1 of at most 10\n<huge@example.net>\tcheckgroups comp #"+huge+" (new to this site: comp)\tnot checked\n"; got != want {
		t.Fatalf("list = %q, want %q", got, want)
	}
	if script := s.script("<huge@example.net>"); !strings.Contains(script, "# Serial: "+huge+"\n") {
		t.Errorf("script:\n%s", script)
	}
}

// A group apply batch may name a group on one moderate and one describe
// line, as a checkgroups script does for a group whose moderation and
// description both change; any other repeat is refused.
func TestApplyModerateAndDescribeOneGroup(t *testing.T) {
	s := newReviewSite(t, 10)
	s.carry("local.test")
	for _, batch := range []string{
		"describe local.test A\ndescribe local.test B\n",
		"moderate local.test true\nmoderate local.test false\n",
		"moderate local.test true\ndescribe local.test A\nmoderate local.test true\n",
		"remove local.test\ndescribe local.test A\n",
	} {
		if _, err := s.service.ApplyGroups([]string{batch}); err == nil || !strings.Contains(err.Error(), "already changed") {
			t.Errorf("batch %q = %v, want a refusal", batch, err)
		}
	}
	if _, err := s.service.ApplyGroups([]string{"describe local.test Moderated now\nmoderate local.test true\n"}); err != nil {
		t.Fatal(err)
	}
	if got := s.lookup("local.test"); got != (groups.Group{Name: "local.test", Moderated: true, Description: "Moderated now"}) {
		t.Fatalf("local.test = %+v", got)
	}
}
