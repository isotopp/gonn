package readerapi_test

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/moderators"
	"github.com/isotopp/gonn/internal/postlimit"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/readerapi"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/submission"
	"github.com/isotopp/gonn/internal/submission/submissiontest"
	"github.com/isotopp/gonn/internal/userdb"
)

const (
	postPath   = readerapi.Prefix + "articles"
	cancelPath = readerapi.Prefix + "articles/cancel"
	postKey    = "d2VudHktdHdvLWNoYXJzLW"
)

// identify sets the name and address for From.
func (n *newsstand) identify(name string) {
	n.t.Helper()
	value, err := json.Marshal(map[string]string{"name": name, "address": "alice@example.net"})
	if err != nil {
		n.t.Fatal(err)
	}
	n.expect(http.StatusNoContent, "", "PUT", readerapi.Prefix+"settings", `{"post-identity":`+string(value)+`}`, n.cookie)
}

// fields are the fields of a request to post.
type fields map[string]any

// request is a post to the open group, with some fields replaced, or left
// out if they are nil. Each number gives another key.
func request(number int, changes fields) string {
	all := fields{"key": fmt.Sprintf("%022d", number), "subject": "Tea", "groups": []string{openGroup}, "text": "Which tea?"}
	for name, value := range changes {
		if all[name] = value; value == nil {
			delete(all, name)
		}
	}
	body, err := json.Marshal(all)
	if err != nil {
		panic(err)
	}
	return string(body)
}

// post posts, and returns the Message-ID.
func (n *newsstand) post(body string) string {
	n.t.Helper()
	got := n.expect(http.StatusOK, "", "POST", postPath, body, n.cookie)
	var answer struct{ MessageID, Result string }
	if err := json.Unmarshal([]byte(got.body), &answer); err != nil || answer.Result != "filed" {
		n.t.Fatalf("the answer %s", got.body)
	}
	return answer.MessageID
}

// refused sends a post or cancel and returns the text of its refusal.
func (n *newsstand) refused(status int, code, path, body string) string {
	n.t.Helper()
	got := n.expect(status, code, "POST", path, body, n.cookie)
	var answer struct{ Error struct{ Text string } }
	if err := json.Unmarshal([]byte(got.body), &answer); err != nil {
		n.t.Fatal(err)
	}
	return answer.Error.Text
}

// source is the article as stored.
func (n *newsstand) source(id string) string {
	n.t.Helper()
	return n.get(http.StatusOK, "", byNumber(openGroup, int(n.article(byID(id)).Groups[0].Number))+"/source").body
}

// The examples of the reference: an answer to an article of somebody else,
// and its cancel.
func TestPostAnswerAndCancel(t *testing.T) {
	testArticles(t, func(t *testing.T, n *newsstand) {
		n.identify("Jürgen Example")
		n.file("<question@example.net>", openGroup, "Subject: Tee\nReferences: <root@example.net>\n\nWhich tea?\n")
		got := n.expect(http.StatusOK, "", "POST", postPath, example(t, "post-request.json"), n.cookie)
		got.isExample(t, "post.json")

		var answer struct{ MessageID string }
		if err := json.Unmarshal([]byte(got.body), &answer); err != nil {
			t.Fatal(err)
		}
		posted := n.article(byID(answer.MessageID))
		for name, want := range map[string]string{
			"From": "Jürgen Example <alice@example.net>", "Subject": "Re: Tee für alle", "Newsgroups": "local.talk,local.other",
			"Followup-To": "local.talk", "References": "<root@example.net> <question@example.net>", "Message-ID": answer.MessageID,
			"MIME-Version": "1.0", "Content-Type": "text/plain; charset=utf-8; format=flowed", "Content-Transfer-Encoding": "8bit",
			"Date": "Wed, 16 Dec 2026 08:00:00 +0000", "User-Agent": "gonn (https://github.com/isotopp/gonn)",
		} {
			if got := posted.header(name); got != want {
				t.Errorf("%s: %q; want %q", name, got, want)
			}
		}
		if want := "[{quote Which tea?    0 0} {text Grüner.    0 0} {signature Jürgen    0 0}]"; fmt.Sprint(posted.Parts) != want {
			t.Errorf("parts %v; want %s", posted.Parts, want)
		}
		if posted.Answers == nil || posted.Answers.MessageID != "<question@example.net>" || !posted.CanCancel || len(posted.Groups) != 2 {
			t.Errorf("the article: %+v", posted)
		}
		if strings.Contains(n.source(answer.MessageID), accountID) {
			t.Error("the article names the account")
		}

		for range 2 {
			n.expect(http.StatusNoContent, "", "POST", cancelPath, example(t, "cancel-request.json"), n.cookie)
		}
		n.get(http.StatusNotFound, "not_found", byID(answer.MessageID))
		// The cancel is in its control group only. The second request made
		// no other.
		n.get(http.StatusNotFound, "not_found", byNumber(openGroup, 3))
		n.get(http.StatusNotFound, "not_found", byNumber("control.cancel", 1))
		n.see("local.*,control.*")
		control := n.article(byNumber("control.cancel", 1))
		if control.header("Control") != "cancel "+answer.MessageID || control.header("From") != posted.header("From") ||
			control.header("Newsgroups") != posted.header("Newsgroups") || control.header("Cancel-Key") == "" {
			t.Errorf("the cancel: %+v", control.Headers)
		}
		n.get(http.StatusNotFound, "not_found", byNumber("control.cancel", 2))
		n.refused(http.StatusForbidden, "group_refused", postPath, request(1, fields{"groups": []string{"control.cancel"}}))
	})
}

// What a user types comes back from the decoder as he typed it, whatever the
// lines, characters and encoding on the way.
func TestTextsComeBack(t *testing.T) {
	const words = "Der Tee zieht drei Minuten und wird dann mit etwas Milch getrunken, wie es hier seit jeher üblich ist."
	tests := []struct {
		name, text string
		// want is the kind, the level and the text of each part. Empty means
		// one part with the text as it is.
		want, encoding string
		// lines are some lines of the body as stored.
		lines []string
	}{
		{name: "plain", text: "One\n\nTwo\nThree", encoding: "7bit"},
		{name: "long paragraph", text: words + "\n" + words, encoding: "8bit",
			lines: []string{"Der Tee zieht drei Minuten und wird dann mit etwas Milch getrunken, wie ", "es hier seit jeher üblich ist."}},
		{name: "runs of blanks", text: "  indented\n" + strings.Repeat("a  b   ", 30) + "c", encoding: "7bit", lines: []string{"   indented"}},
		{name: "long word", text: "See " + "https://example.net/" + strings.Repeat("x", 200) + " for more", encoding: "7bit"},
		{name: "word longer than a line may be", text: "a " + strings.Repeat("茶", 400) + " z", encoding: "quoted-printable"},
		{name: "starts like a mailbox", text: "From here\n From there\n.\n..dot", encoding: "7bit", lines: []string{" From here", "  From there", ".", "..dot"}},
		{name: "marks in the middle", text: strings.Repeat("x", 70) + " > y " + strings.Repeat("z", 70), encoding: "7bit", lines: []string{" > y "}},
		{name: "separator in the middle", text: strings.Repeat("x", 70) + " -- " + strings.Repeat("z", 80), encoding: "7bit"},
		{name: "separator before a long word", text: "-- " + strings.Repeat("z", 80), encoding: "7bit"},
		{name: "blanks at the end", text: "one  \ntwo \n  \nthree", want: "{text 0 one\ntwo\n\nthree}", encoding: "7bit"},
		{name: "line ends and controls", text: "one\r\ntwo\rth\x00r\x1bee\tfour\n\n", want: "{text 0 one\ntwo\nthree\tfour}", encoding: "7bit"},
		{name: "quotations", text: "> > " + words + "\n>> b\n> a\n>\n> -- \n> Bob\nText\n-- \nAlice\n" + words, encoding: "8bit",
			want:  "{quote 2 " + words + "\nb} {quote 1 a\n\n-- \nBob} {text 0 Text} {signature 0 Alice\n" + words + "}",
			lines: []string{">> b", "> a", ">", "> -- ", "-- "}},
		{name: "signature", text: words + "\n-- \n" + words[:78] + "é\n  /\\_/\\\n" + strings.Repeat("a b ", 20) + "c", encoding: "8bit",
			want:  "{text 0 " + words + "} {signature 0 " + words[:78] + "é\n  /\\_/\\\n" + strings.Repeat("a b ", 20) + "c}",
			lines: []string{"-- ", words[:78] + "é", "   /\\_/\\", strings.Repeat("a b ", 18), "a b a b c"}},
		{name: "two separators", text: "-- \n" + words[:80] + "\n-- \nAlice", encoding: "7bit",
			want:  "{text 0 -- \n" + words[:79] + "} {signature 0 Alice}",
			lines: []string{words[:72], words[72:79]}},
		{name: "bidi", text: "a\u202Eb\u2066", encoding: "8bit"},
		{name: "markup", text: "<script>alert(1)</script> =?utf-8?Q?x?= =41", encoding: "7bit"},
	}
	testArticles(t, func(t *testing.T, n *newsstand) {
		n.identify("Alice")
		for i, test := range tests {
			id := n.post(request(i, fields{"text": test.text}))
			var got struct {
				Parts []struct {
					Kind  string
					Level int
					Text  string
				}
			}
			if err := json.Unmarshal([]byte(n.get(http.StatusOK, "", byID(id)).body), &got); err != nil {
				t.Fatal(err)
			}
			want := test.want
			if want == "" {
				want = "{text 0 " + test.text + "}"
			}
			if parts := strings.Trim(fmt.Sprint(got.Parts), "[]"); parts != strings.Trim(want, "[]") {
				t.Errorf("%s:\n%q\nwant\n%q", test.name, parts, want)
			}
			header, body, _ := strings.Cut(n.source(id), "\r\n\r\n")
			if !strings.Contains(header, "Content-Transfer-Encoding: "+test.encoding+"\r\n") {
				t.Errorf("%s: not %s:\n%s", test.name, test.encoding, header)
			}
			for _, line := range test.lines {
				if !strings.Contains("\r\n"+body, "\r\n"+line+"\r\n") {
					t.Errorf("%s: no line %q in\n%q", test.name, line, body)
				}
			}
			for line := range strings.SplitSeq(body, "\r\n") {
				if len(line) > 998 {
					t.Errorf("%s: a line of %d bytes", test.name, len(line))
				}
			}
		}
	})
}

// The name in From stays a name and the subject a subject. Neither can add a
// field or an address.
func TestHeadersOfAPost(t *testing.T) {
	testArticles(t, func(t *testing.T, n *newsstand) {
		post := 0
		check := func(name, from, subject string) {
			t.Helper()
			n.identify(name)
			id := n.post(request(post, fields{"subject": subject}))
			post++
			got := n.article(byID(id))
			if got.header("From") != from || got.header("Subject") != strings.TrimSpace(subject) {
				t.Errorf("From %q, Subject %q; want %q, %q", got.header("From"), got.header("Subject"), from, subject)
			}
			header, _, _ := strings.Cut(n.source(id), "\r\n\r\n")
			parsed, err := mail.ReadMessage(strings.NewReader(header + "\r\n\r\n"))
			if err != nil {
				t.Fatal(err)
			}
			addresses, err := parsed.Header.AddressList("From")
			if err != nil || len(addresses) != 1 || addresses[0].Address != "alice@example.net" || addresses[0].Name != strings.TrimSpace(name) {
				t.Errorf("From is %v, %v for the name %q", addresses, err, name)
			}
			for line := range strings.SplitSeq(header, "\r\n") {
				name, _, _ := strings.Cut(line, ":")
				if strings.Contains(line, "=?") && len(line) > 76 || strings.TrimSpace(line) == "" || strings.ContainsFunc(line, func(r rune) bool { return r > '~' }) {
					t.Errorf("the line %q", line)
				}
				if name == "X-Evil" || name == "Approved" {
					t.Errorf("a field was added:\n%s", header)
				}
			}
		}
		check("", "alice@example.net", "Tea")
		check("Alice Example", "Alice Example <alice@example.net>", "Re: Tea, \"green\" <b@example.net>")
		check(`Example, "Alice" <boss@example.net>`, `"Example, \"Alice\" <boss@example.net>" <alice@example.net>`, "Re:  Grüner   Tee")
		check(`back\slash`, `"back\\slash" <alice@example.net>`, strings.Repeat("Tee ", 120))
		check("Jürgen, Köln <a@b>", `"Jürgen, Köln <a@b>" <alice@example.net>`, strings.Repeat("ü", 500))
		check("=?utf-8?Q?Boss_=3Cboss=40example.net=3E?=", "=?utf-8?Q?Boss_=3Cboss=40example.net=3E?= <alice@example.net>", "=?utf-8?Q?Tea?=")
		check(strings.Repeat("茶", 128), strings.Repeat("茶", 128)+" <alice@example.net>", "茶 tea "+strings.Repeat("茶", 100))
		check("Alice\u202Eecila\u2066", "Alice\u202Eecila\u2066 <alice@example.net>", "a\u202Eb")

		n.identify("Alice")
		for _, change := range []fields{
			{"subject": "Tea\r\nX-Evil: 1"}, {"subject": "Tea\nApproved: me@example.net"}, {"subject": "Tea\u2028x"}, {"subject": "a\x00b"},
		} {
			n.refused(http.StatusBadRequest, "bad_request", postPath, request(post, change))
		}
		for _, change := range []fields{
			{"groups": []string{openGroup + "\r\nX-Evil: 1"}}, {"groups": []string{openGroup + "," + otherGroup}},
			{"followupTo": []string{openGroup + "\r\nX-Evil: 1"}},
		} {
			n.refused(http.StatusForbidden, "group_refused", postPath, request(post, change))
		}
		n.refused(http.StatusNotFound, "not_found", postPath, request(post, fields{"answers": "<a@example.net>\r\nX-Evil: 1"}))
	})
}

// References gets the answered article's own Message-ID. Of a list that is
// too long, the first ID and the last ones stay.
func TestReferencesAndGroupsOfAnAnswer(t *testing.T) {
	testArticles(t, func(t *testing.T, n *newsstand) {
		n.identify("Alice")
		var ids []string
		for i := range 40 {
			ids = append(ids, fmt.Sprintf("<%03d.%s@example.net>", i, strings.Repeat("x", 13)))
		}
		n.file("<long@example.net>", openGroup, "Subject: Long\nReferences: "+strings.Join(ids, "\n ")+"\nFollowup-To: "+otherGroup+", "+otherGroup+"\n\nx\n")
		n.file("<mail@example.net>", openGroup, "Subject: Mail\nFollowup-To: poster\nReferences: <a@example.net><b@example.net> broken <a@example.net>\n\nx\n")

		posted := n.article(byID(n.post(request(1, fields{"answers": "<long@example.net>", "groups": nil}))))
		// Each ID has 32 characters with its blank. With the field's name
		// and the last ID, 30 of them have 11+30*32+19 = 990.
		want := strings.Join(append(append(ids[:1:1], ids[11:]...), "<long@example.net>"), " ")
		if got := posted.header("References"); got != want || posted.header("Newsgroups") != otherGroup {
			t.Errorf("Newsgroups %s, References of %d bytes\n%s\nwant\n%s", posted.header("Newsgroups"), len(got), got, want)
		}

		toPoster := fields{"answers": "<mail@example.net>", "groups": nil}
		n.refused(http.StatusForbidden, "answer_by_mail", postPath, request(2, toPoster))
		toPoster["groups"], toPoster["followupTo"] = []string{openGroup}, []string{"poster"}
		posted = n.article(byID(n.post(request(2, toPoster))))
		if got := posted.header("References"); got != "<a@example.net> <b@example.net> <mail@example.net>" || posted.header("Followup-To") != "poster" {
			t.Errorf("References %s, Followup-To %s", got, posted.header("Followup-To"))
		}
	})
}

// Every refusal has its code and the reason NNRP gives. The refused post can
// be corrected and sent with the same key.
func TestRefusedPosts(t *testing.T) {
	testArticles(t, func(t *testing.T, n *newsstand) {
		n.file("<secret@example.net>", hiddenGroup, "Subject: Secret\n\nx\n")
		refuse := func(status int, code, text string, changes fields) {
			t.Helper()
			if got := n.refused(status, code, postPath, request(1, changes)); got != text {
				t.Errorf("%s: %q; want %q", code, got, text)
			}
		}
		refuse(http.StatusForbidden, "no_post_identity", "Set your name and address for posts first.", nil)
		n.identify("Alice")
		for _, change := range []fields{
			{"key": nil}, {"key": "short"}, {"key": postKey + "/"}, {"key": strings.Repeat("k", 65)}, {"subject": " "}, {"subject": strings.Repeat("s", 501)},
			{"text": " \n\x00"}, {"groups": nil}, {"groups": []string{}}, {"groups": []string{openGroup, openGroup}}, {"from": "mallory@example.net"},
		} {
			n.refused(http.StatusBadRequest, "bad_request", postPath, request(1, change))
		}
		for _, id := range []string{"<secret@example.net>", "<unknown@example.net>", "none"} {
			refuse(http.StatusNotFound, "not_found", "The article to answer is not here.", fields{"answers": id})
		}
		for _, group := range []string{hiddenGroup, "private.unknown"} {
			refuse(http.StatusForbidden, "group_refused", "Posting is prohibited in "+group+".", fields{"groups": []string{openGroup, group}})
		}
		refuse(http.StatusRequestEntityTooLarge, "too_large", "Article exceeds the size limit.", fields{"text": strings.Repeat("tea ", 40000)})
		settings := n.admission.State().Articles
		settings.CrosspostLimit = 1
		n.admission.PublishArticles(settings)
		refuse(http.StatusForbidden, "post_refused", "Post exceeds the crosspost limit.", fields{"groups": []string{openGroup, otherGroup}})
		refuse(http.StatusForbidden, "post_refused", "The post quotes more than 8 levels deep; remove old quotations.", fields{"text": ">>>>>>>>> old\nnew"})
		refuse(http.StatusForbidden, "post_refused", "This site does not send mail to moderators.", fields{"groups": []string{reviewGroup}})

		n.state.SetLowSpace("test", 0, 0)
		refuse(http.StatusServiceUnavailable, "unavailable", "Posting is temporarily unavailable. Try again.", fields{"text": "while the disk is full"})
		n.state.ClearLowSpace("test")

		n.settings.PostLimits = postlimit.Limits{Posts: 1}
		n.core.Publish(n.settings)
		n.post(request(1, nil))
		refuse(http.StatusConflict, "key_used", "Another post was already sent with this key. To send this one as well, use a new key.", fields{"text": "Other"})
		over := n.expect(http.StatusTooManyRequests, "post_limit", "POST", postPath, request(2, nil), n.cookie)
		if over.header.Get("Retry-After") != "3600" || !strings.Contains(over.body, "Posts per hour are limited to 1; the next is possible at 2026-12-16 09:00:00 UTC.") {
			t.Errorf("over the limit: %s", over.text())
		}
		// The post that is sent again does not count.
		n.post(request(1, nil))

		n.settings.PathIdentity = "unqualified"
		n.core.Publish(n.settings)
		n.refused(http.StatusForbidden, "post_refused", postPath, request(3, nil))
		n.expect(http.StatusUnauthorized, "no_session", "POST", postPath, request(1, nil))
	})
}

// note reads, or changes, the note of a post in the reader's database.
func (n *newsstand) note(use func(*userdb.DB) error) {
	n.t.Helper()
	db, err := n.users.Borrow(n.t.Context(), accountID)
	if err != nil {
		n.t.Fatal(err)
	}
	defer db.Return()
	if err := use(db); err != nil {
		n.t.Fatal(err)
	}
}

// A post that is sent again is the same article and gets the same answer,
// whatever became of the first answer, the article or the note of it.
func TestPostSentAgain(t *testing.T) {
	testArticles(t, func(t *testing.T, n *newsstand) {
		n.identify("Alice")
		n.settings.PostLimits = postlimit.Limits{Posts: 2}
		n.core.Publish(n.settings)
		body := request(1, nil)

		// Filed, but not on disk yet.
		n.syncNow = func(context.Context) error { return errors.New("disk on fire") }
		for range 2 {
			n.refused(http.StatusServiceUnavailable, "unavailable", postPath, body)
		}
		n.refused(http.StatusConflict, "key_used", postPath, request(1, fields{"text": "Other"}))
		n.syncNow = func(context.Context) error { return nil }
		id := n.post(body)

		again := func(when string) {
			t.Helper()
			if got := n.post(body); got != id {
				t.Errorf("%s: %s; want %s", when, got, id)
			}
		}
		n.restart()
		again("after a restart")
		n.note(func(db *userdb.DB) error { return db.RemoveSentPost(t.Context(), id) })
		n.note(func(db *userdb.DB) error {
			return db.ChangeSettings(t.Context(), map[string]json.RawMessage{"post-identity": nil})
		})
		again("without the note and the name")
		n.refused(http.StatusConflict, "key_used", postPath, request(1, fields{"subject": "Other"}))
		n.get(http.StatusNotFound, "not_found", byNumber(openGroup, 2))
		n.expect(http.StatusNoContent, "", "POST", cancelPath, `{"messageId":"`+id+`"}`, n.cookie)
		again("after a cancel")
		n.get(http.StatusNotFound, "not_found", byID(id))

		// Another account's post with the same key is another one.
		const bob = "0123456789abcdef0123456789abcdef"
		accounts := "users:\n  - {username: bob, account-id: " + bob + ", groups: local.*, verifier: '" + verifier + "'}\n"
		if err := os.WriteFile(filepath.Join(n.dir, reader.AccountsFile), []byte(accounts), 0o600); err != nil {
			t.Fatal(err)
		}
		var err error
		if n.settings.Accounts, err = reader.ReadAccounts(n.dir); err != nil {
			t.Fatal(err)
		}
		n.core.Publish(n.settings)
		n.startSession(bob)
		n.identify("Bob")
		if got := n.post(body); got == id {
			t.Error("two accounts share a Message-ID")
		}
	})
}

// send sends a post without waiting, and gives the status of the answer.
func (n *newsstand) send(ctx context.Context, body string) <-chan string {
	n.t.Helper()
	r, err := http.NewRequestWithContext(ctx, "POST", "https://news.example"+postPath, strings.NewReader(body))
	if err != nil {
		n.t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", strings.TrimPrefix(n.cookie, "Cookie: "))
	status := make(chan string, 1)
	go func() {
		resp, err := n.client.Do(r)
		if err != nil {
			status <- "broken"
			return
		}
		defer resp.Body.Close()
		status <- resp.Status
	}()
	return status
}

// The end of a request does not end its post. The same post that comes
// meanwhile waits for it. When gonn stops, posts end at once.
func TestThePostOutlivesItsRequest(t *testing.T) {
	testArticles(t, func(t *testing.T, n *newsstand) {
		n.identify("Alice")
		synced := make(chan struct{})
		n.syncNow = func(ctx context.Context) error {
			select {
			case <-synced:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		send := func(ctx context.Context, number int) <-chan string {
			status := n.send(ctx, request(number, nil))
			synctest.Wait()
			return status
		}
		ctx, breakConnection := context.WithCancel(t.Context())
		first := send(ctx, 1)
		breakConnection()
		if got := <-first; got != "broken" {
			t.Fatalf("the first request: %s", got)
		}
		second := send(t.Context(), 1)
		// Longer than the server's own limits for a request.
		time.Sleep(30 * time.Second)
		close(synced)
		if got := <-second; got != "200 OK" {
			t.Errorf("the second request: %s", got)
		}
		n.get(http.StatusNotFound, "not_found", byNumber(openGroup, 2))

		synced = make(chan struct{})
		third := send(t.Context(), 2)
		n.stop()
		if got := <-third; got != "503 Service Unavailable" {
			t.Errorf("a post while gonn stops: %s", got)
		}
	})
}

// A disk that does not answer holds nobody's places for long: not for the
// post, nor for the question whether an earlier one was filed, nor for those
// that wait for another attempt.
func TestAStalledDiskDoesNotLockThePosterOut(t *testing.T) {
	testArticles(t, func(t *testing.T, n *newsstand) {
		n.identify("Alice")
		n.syncNow = func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		}
		for number := range 8 {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
			<-n.send(ctx, request(number%2, nil))
			cancel()
		}
		time.Sleep(10 * time.Minute)
		n.get(http.StatusOK, "", groupsPath)
	})
}

// A post that fails for a reason at the server is no refusal.
func TestFailedPostsAreCountedAsFailed(t *testing.T) {
	testArticles(t, func(t *testing.T, n *newsstand) {
		n.identify("Alice")
		n.syncNow = func(context.Context) error { return errors.New("disk on fire") }
		n.refused(http.StatusServiceUnavailable, "unavailable", postPath, request(1, nil))
		n.refused(http.StatusForbidden, "group_refused", postPath, request(2, fields{"groups": []string{hiddenGroup}}))
		for _, call := range n.web.Snapshot().Calls {
			if call.Name == "POST /articles" && (call.Requests[counters.WebFailed] != 1 || call.Requests[counters.WebRefused] != 1) {
				t.Errorf("failed %d, refused %d; want 1 of each", call.Requests[counters.WebFailed], call.Requests[counters.WebRefused])
			}
		}
	})
}

// A post to a moderated group is mailed once. If it is not known whether the
// mail went out, gonn does not send it again by itself.
func TestPostToAModerator(t *testing.T) {
	testArticles(t, func(t *testing.T, n *newsstand) {
		n.identify("Alice")
		roots := x509.NewCertPool()
		server := func(options submissiontest.Options) *submissiontest.Server {
			t.Helper()
			mail := submissiontest.Start(t, options)
			roots.AppendCertsFromPEM(submissiontest.CA())
			n.settings.Mail = submission.Settings{
				Address: mail.Address, Username: submissiontest.Username, Password: submissiontest.Password, From: "news@example.net", RootCAs: roots,
			}
			n.core.Publish(n.settings)
			return mail
		}
		var err error
		if n.settings.Moderators, err = moderators.Parse([]byte("local.review:mod@example.net\n")); err != nil {
			t.Fatal(err)
		}
		body := func(number int) string {
			return request(number, fields{"groups": []string{reviewGroup}, "text": "Grüner Tee"})
		}
		mailed := func(number int) string {
			t.Helper()
			got := n.expect(http.StatusOK, "", "POST", postPath, body(number), n.cookie).body
			var answer struct{ MessageID, Result string }
			if err := json.Unmarshal([]byte(got), &answer); err != nil || answer.Result != "mailed" {
				t.Fatalf("the answer %s", got)
			}
			return answer.MessageID
		}

		// A mail that surely did not go out can be tried again.
		refusing := server(submissiontest.Options{Replies: map[submissiontest.Stage]string{submissiontest.AUTH: "454 Try later"}})
		if got := n.refused(http.StatusServiceUnavailable, "mail_failed", postPath, body(1)); got != "The mail server cannot be used; try again later." {
			t.Errorf("a failed login: %s", got)
		}
		// This server takes no 8-bit text.
		taking := server(submissiontest.Options{Extensions: []string{"AUTH PLAIN"}})
		id := mailed(1)
		n.restart()
		if again := mailed(1); again != id || len(taking.Messages()) != 1 || len(refusing.Messages()) != 0 {
			t.Errorf("sent again: %s and %s, %d mails", id, again, len(taking.Messages()))
		}
		n.get(http.StatusNotFound, "not_found", byID(id))

		lost := server(submissiontest.Options{Drop: submissiontest.Text})
		for range 2 {
			n.refused(http.StatusConflict, "unconfirmed", postPath, body(2))
		}
		commands := len(lost.Commands())
		n.refused(http.StatusConflict, "unconfirmed", postPath, body(2))
		if len(lost.Commands()) != commands {
			t.Error("a post that the moderator may have got was mailed again")
		}

		// The connection breaks while the mail server works. The post sent
		// again gets the result of the first one.
		slow := server(submissiontest.Options{Hold: submissiontest.Text})
		ctx, breakConnection := context.WithCancel(t.Context())
		first := n.send(ctx, body(4))
		<-slow.Reached()
		breakConnection()
		if got := <-first; got != "broken" {
			t.Fatalf("the first request: %s", got)
		}
		second := n.send(t.Context(), body(4))
		slow.Release()
		if got := <-second; got != "200 OK" || len(slow.Messages()) != 1 {
			t.Errorf("the second request: %s, %d mails", got, len(slow.Messages()))
		}

		// gonn was killed while it mailed.
		working := server(submissiontest.Options{})
		id = mailed(3)
		n.note(func(db *userdb.DB) error {
			note, _, err := db.SentPost(t.Context(), id)
			if err != nil {
				return err
			}
			note.State = userdb.PostMailing
			return db.KeepSentPost(t.Context(), note)
		})
		n.refused(http.StatusConflict, "unconfirmed", postPath, body(3))
		if len(working.Messages()) != 1 {
			t.Errorf("%d mails; want 1", len(working.Messages()))
		}
		// The moderator did get it, and has published it.
		n.file(id, reviewGroup, "Approved: mod@example.net\nSubject: Tea\n\nGrüner Tee\n")
		if again := mailed(3); again != id {
			t.Errorf("sent again after its publication: %s; want %s", again, id)
		}
	})
}

// Only the reader's own article can be cancelled, and while a cancel would be
// accepted. Nothing tells a foreign article from one that is not there.
func TestRefusedCancels(t *testing.T) {
	testArticles(t, func(t *testing.T, n *newsstand) {
		n.identify("Alice")
		cancel := func(id string) string { return `{"messageId":"` + id + `"}` }
		n.file("<foreign@example.net>", openGroup, "Subject: Foreign\n\nx\n")
		n.file("<secret@example.net>", hiddenGroup, "Subject: Secret\n\nx\n")
		want := ""
		for _, id := range []string{"<foreign@example.net>", "<secret@example.net>", "<unknown@example.net>", "", "x"} {
			got := n.expect(http.StatusNotFound, "not_found", "POST", cancelPath, cancel(id), n.cookie).text()
			if want == "" {
				want = got
			}
			if got != want {
				t.Errorf("%q: %s; want %s", id, got, want)
			}
		}

		id := n.post(request(1, fields{"groups": []string{openGroup, otherGroup}}))
		check := func(status int, code string, want bool) {
			t.Helper()
			if got := n.article(byID(id)).CanCancel; got != want {
				t.Errorf("canCancel is %t; want %t", got, want)
			}
			n.refused(status, code, cancelPath, cancel(id))
		}
		all := n.settings.Accounts
		text, err := os.ReadFile(filepath.Join(n.dir, reader.AccountsFile))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(n.dir, reader.AccountsFile), bytes.Replace(text, []byte("local.*"), []byte("'local.*,!local.other'"), 1), 0o600); err != nil {
			t.Fatal(err)
		}
		if n.settings.Accounts, err = reader.ReadAccounts(n.dir); err != nil {
			t.Fatal(err)
		}
		n.core.Publish(n.settings)
		check(http.StatusForbidden, "group_refused", false)
		n.settings.Accounts = all
		catalogue := n.settings.Catalogue
		if n.settings.Catalogue, err = groups.NewCatalogue([]groups.Group{{Name: openGroup}, {Name: otherGroup, Moderated: true}}); err != nil {
			t.Fatal(err)
		}
		n.core.Publish(n.settings)
		check(http.StatusForbidden, "moderated", false)
		n.settings.Catalogue = catalogue
		n.core.Publish(n.settings)
		if !n.article(byID(id)).CanCancel {
			t.Error("the article cannot be cancelled")
		}
		time.Sleep(ownerWindow)
		check(http.StatusNotFound, "not_found", false)
	})
}

// A post that the spam filter refuses has the reason as its text. The corrected
// one can have the same key, and a cancel works.
func TestPostsThatTheSpamFilterRefuses(t *testing.T) {
	testArticles(t, func(t *testing.T, n *newsstand) {
		n.identify("Alice")
		settings := spamfilter.DefaultSettings()
		settings.Body, settings.BodyLimit = spamfilter.Drop, 1
		n.spam.Publish(settings)
		text := fields{"text": "Come to the summer party of the club on Saturday, and bring some cake."}
		id := n.post(request(1, text))
		if again := n.post(request(1, text)); again != id {
			t.Errorf("sent again: %s; want %s", again, id)
		}
		for range 2 {
			if got := n.refused(http.StatusForbidden, "post_refused", postPath, request(2, text)); got != "The same text was posted too often." {
				t.Errorf("refused with %q", got)
			}
		}
		n.post(request(2, fields{"text": "Another text"}))
		n.expect(http.StatusNoContent, "", "POST", cancelPath, `{"messageId":"`+id+`"}`, n.cookie)
	})
}
