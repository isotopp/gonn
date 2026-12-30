package tests

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Whoever judges an article sees the same text of it in the terminal and in the browser,
// with the characters that would hide something as their numbers. The article is a control
// message that a rule of the spam filter hits too, so that it is in all of the places.
func TestAnArticleLooksTheSameEverywhere(t *testing.T) {
	t.Parallel()
	s := startControlSite(t, nil)
	kris := s.openWebAdmin()
	s.command("spam", "rule", "add", "cheap", "--field", "subject", "--pattern", "cheap")
	conn, reader := dialIHAVEPeer(t, s.binary, s.site)
	defer conn.Close()
	const id = "<hidden@example.net>"
	raw := ihaveArticle(id, "local.admin", time.Now(), "Approved: admin@example.net\r\nControl: newgroup local.first\r\n",
		"plain \u202Eevil\u202C a\u200Bb\r\n> quoted \u2066x\u2069\r\n-- \r\nsigned \u202E\r\n")
	raw = strings.Replace(raw, "From: Poster ", "From: =?UTF-8?Q?=E2=80=AEreniw=E2=80=AC?= ", 1)
	raw = strings.Replace(raw, "Subject: Fixture", "Subject: =?UTF-8?Q?cheap=E2=80=8Bpills_=E2=80=AEgpj.exe?=", 1)
	offerArticle(t, conn, reader, id, raw, 235)

	const (
		sender  = "[U+202E]reniw[U+202C] <poster@example.net>"
		subject = "cheap[U+200B]pills [U+202E]gpj.exe"
		body    = "plain [U+202E]evil[U+202C] a[U+200B]b\n> quoted [U+2066]x[U+2069]\n-- \nsigned [U+202E]"
	)
	type article struct {
		Headers []struct{ Name, Value string }
		Text    string
	}
	var shown, viewed, pending struct{ Article article }
	var listed struct {
		Hits []struct{ Sender, Subject string }
	}
	var found struct {
		Rows []struct{ Sender, Subject string }
	}
	var control struct{ Article article }
	for _, answer := range []struct {
		text string
		into any
	}{
		{s.command("spam", "show", id, "--output", "json"), &shown},
		{s.command("group", "control", "show", id, "--output", "json"), &pending},
		{s.command("spam", "list", "--output", "json"), &listed},
		{kris.call(http.StatusOK, "GET", "/admin/api/spam/article?id="+url.QueryEscape(id), ""), &viewed},
		{kris.call(http.StatusOK, "GET", "/admin/api/spam/hits", ""), &found},
		{kris.call(http.StatusOK, "GET", "/admin/api/control-messages/"+url.PathEscape(id), ""), &control},
	} {
		if err := json.Unmarshal([]byte(answer.text), answer.into); err != nil {
			t.Fatalf("%v in %s", err, answer.text)
		}
	}
	for name, got := range map[string]article{
		"spam show": shown.Article, "group control show": pending.Article,
		"a hit in the browser": viewed.Article, "a control message in the browser": control.Article,
	} {
		fields := map[string]string{}
		for _, header := range got.Headers {
			fields[header.Name] = header.Value
		}
		if fields["From"] != sender || fields["Subject"] != subject || strings.TrimSuffix(got.Text, "\n") != body {
			t.Errorf("%s: %q, %q, %q", name, fields["From"], fields["Subject"], got.Text)
		}
	}
	if len(listed.Hits) != 1 || listed.Hits[0].Sender != sender || listed.Hits[0].Subject != subject {
		t.Errorf("spam list: %+v", listed)
	}
	if len(found.Rows) != 1 || found.Rows[0].Sender != sender || found.Rows[0].Subject != subject {
		t.Errorf("the hits in the browser: %+v", found)
	}
	for name, text := range map[string]string{
		"spam show": s.command("spam", "show", id), "group control show": s.command("group", "control", "show", id),
	} {
		if !strings.Contains(text, "\nSubject: "+subject+"\n") || !strings.Contains(text, "\nFrom: "+sender+"\n") || !strings.Contains(text, "\n\n"+body+"\n") {
			t.Errorf("%s prints\n%s", name, text)
		}
	}
	if text := s.command("spam", "list"); !strings.Contains(text, "  "+sender+"  "+subject+"\n") {
		t.Errorf("spam list prints\n%s", text)
	}
}
