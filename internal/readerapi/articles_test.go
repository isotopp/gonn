package readerapi_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/admissionstate"
	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articles/articlestest"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/readerapi"
	"github.com/isotopp/gonn/internal/site"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spool"
	"github.com/isotopp/gonn/internal/storage"
	"github.com/isotopp/gonn/internal/userdb"
)

// The groups of a newsstand. The account sees local.* only.
const (
	openGroup   = "local.talk"
	otherGroup  = "local.other"
	hiddenGroup = "private.hidden"
	// reviewGroup is moderated.
	reviewGroup = "local.review"
)

// ownerWindow is how long a newsstand lets a poster cancel.
const ownerWindow = time.Hour

// noDelivery stands in for outbound delivery.
type noDelivery struct{}

func (noDelivery) Enqueue(string, article.Parsed, spool.Token, time.Time) {}
func (noDelivery) ExpireQueues(time.Time) (int, error)                    { return 0, nil }

// newsstand is the interface with groups, articles and a session.
type newsstand struct {
	*api
	admission *admission.Service
	spam      *spamfilter.Filter
	cookie    string
	// state can stop the admission of articles, and syncNow stands for the
	// wait until a post is on disk.
	state   *admissionstate.Tracker
	syncNow func(context.Context) error
	// stop tells the interface that gonn stops, and serve starts a new one.
	stop, serve func()
	server      *httptest.Server
	web         counters.WebReader
}

// restart begins again with what is on disk.
func (n *newsstand) restart() {
	n.t.Helper()
	n.stop()
	n.server.Close()
	if err := n.users.Close(); err != nil {
		n.t.Fatal(err)
	}
	n.users = userdb.Open(filepath.Join(n.dir, "users"))
	n.serve()
}

// testArticles runs a test with a newsstand, on 2026-12-16.
func testArticles(t *testing.T, run func(*testing.T, *newsstand)) {
	t.Helper()
	test(t, func(t *testing.T, a *api) {
		time.Sleep(time.Until(time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)))
		storageDir := filepath.Join(a.dir, "storage")
		if err := os.Mkdir(storageDir, 0o700); err != nil {
			t.Fatal(err)
		}
		controls, err := metadata.Open(t.Context(), filepath.Join(storageDir, metadata.Filename))
		if err != nil {
			t.Fatal(err)
		}
		defer controls.Close()
		history := articlestest.Open(t, storageDir, articles.Options{})
		if err := spool.Create(filepath.Join(storageDir, "default.cycbuff"), 1<<20); err != nil {
			t.Fatal(err)
		}
		manager, err := storage.Open(a.dir, storageDir, spool.Options{}, history)
		if err != nil {
			t.Fatal(err)
		}
		defer manager.Close()
		a.settings.PathIdentity = "news.example"
		a.settings.Catalogue, err = groups.NewCatalogue([]groups.Group{{Name: openGroup}, {Name: otherGroup}, {Name: hiddenGroup}, {Name: reviewGroup, Moderated: true}})
		if err != nil {
			t.Fatal(err)
		}
		limits := site.DefaultArticleSettings()
		limits.OwnerWithdrawalWindow = ownerWindow
		state := admissionstate.New(nil)
		spam := spamfilter.New(spamfilter.DefaultSettings())
		n := &newsstand{api: a, state: state, spam: spam, admission: admission.New(admission.Options{
			Site: a.dir, History: history, Controls: controls, Storage: manager, Delivery: noDelivery{},
			Articles: limits, Groups: a.settings.Catalogue, State: state, Spam: spam,
		})}
		n.syncNow = func(context.Context) error { return nil }
		n.serve = func() {
			stopping := make(chan struct{})
			n.stop = func() { close(stopping) }
			a.core = reader.New(reader.Options{
				Admission: n.admission, Articles: history, Storage: manager,
				SyncNow: func(ctx context.Context) error { return n.syncNow(ctx) },
			}, a.settings)
			n.server = httptest.NewTestServer(t, readerapi.New(readerapi.Options{
				Readers: a.core, Users: a.users, Logins: a.logins, Stopping: stopping, Counters: &n.web,
			}))
			// As the real server: the deadlines of a long call must move.
			n.server.Config.ReadTimeout, n.server.Config.WriteTimeout = 15*time.Second, 15*time.Second
			n.server.EnableHTTP2 = true
			a.client = n.server.Client()
		}
		n.serve()
		defer func() { n.server.Close() }()
		n.startSession(accountID)
		run(t, n)
	})
}

// startSession starts a session of an account, whose password has the
// verifier, without a login, which would hash it.
func (n *newsstand) startSession(account string) {
	n.t.Helper()
	db, err := n.users.Borrow(n.t.Context(), account)
	if err != nil {
		n.t.Fatal(err)
	}
	defer db.Return()
	if err := db.AddSession(n.t.Context(), sha256.Sum256(make([]byte, 32)), passwordMark); err != nil {
		n.t.Fatal(err)
	}
	n.cookie = "Cookie: __Secure-gonn-session=" + account + "." + base64.RawURLEncoding.EncodeToString(make([]byte, 32))
}

// passwordMark is the SHA-256 of the verifier, in hexadecimal.
var passwordMark = fmt.Sprintf("%x", sha256.Sum256([]byte(verifier)))

// identity is the account's, without a password hash.
func (n *newsstand) identity() reader.Identity {
	n.t.Helper()
	identity, ok := n.core.Resume(accountID, passwordMark)
	if !ok {
		n.t.Fatal("the account is not valid")
	}
	return identity
}

// file files an article as a peer sends it. rest is the further header
// lines, an empty line and the body, with bare line feeds.
func (n *newsstand) file(id, newsgroups, rest string) {
	n.t.Helper()
	raw := "Path: upstream.example!not-for-mail\nFrom: =?utf-8?Q?J=C3=BCrgen?= <juergen@example.net>\nNewsgroups: " + newsgroups +
		"\nDate: " + time.Now().UTC().Format(time.RFC1123Z) + "\nMessage-ID: " + id + "\n" + rest
	transfer := admission.Transfer{Peer: "upstream", Identities: []string{"upstream.example"}, PathIdentity: n.settings.PathIdentity}
	got, err := n.admission.File(n.t.Context(), transfer, id, []byte(strings.ReplaceAll(raw, "\n", "\r\n")))
	if got != counters.TransferAccepted {
		n.t.Fatalf("filing %s: %v, %v", id, got, err)
	}
}

// cancel files a cancel of an article that has no Cancel-Lock.
func (n *newsstand) cancel(id string) {
	n.t.Helper()
	n.file("<cancel."+id[1:], openGroup, "Subject: cmsg\nControl: cancel "+id+"\n\ncancel\n")
}

// get sends a GET request with the session and expects a status.
func (n *newsstand) get(status int, code, path string, headers ...string) reply {
	n.t.Helper()
	return n.expect(status, code, "GET", path, "", append(headers, n.cookie)...)
}

func byNumber(group string, number int) string {
	return fmt.Sprintf("%sgroups/%s/articles/%d", readerapi.Prefix, group, number)
}

func byID(id string) string { return readerapi.Prefix + "articles/" + url.PathEscape(id) }

type membership struct {
	Group  string
	Number int64
}

type part struct {
	Kind, Text, Name, Type, UnknownCharset string
	Number, Size                           int
}

// shown is what the tests read of an article's answer.
type shown struct {
	MessageID string
	Groups    []membership
	Answers   *struct {
		MessageID string
		Groups    []membership
	}
	CanCancel bool
	Headers   []struct{ Name, Value string }
	Parts     []part
	Cut       []string
}

func (s shown) header(name string) string {
	for _, header := range s.Headers {
		if header.Name == name {
			return header.Value
		}
	}
	return ""
}

func (n *newsstand) article(path string) shown {
	n.t.Helper()
	var got shown
	if err := json.Unmarshal([]byte(n.get(http.StatusOK, "", path).body), &got); err != nil {
		n.t.Fatal(err)
	}
	return got
}

// The article of the example in the reference, by its number in either group
// and by its Message-ID.
func TestReadAnArticle(t *testing.T) {
	testArticles(t, func(t *testing.T, n *newsstand) {
		n.file("<question@example.net>", openGroup, "Subject: Tea\n\nWhich tea?\n")
		n.file("<other@example.net>", otherGroup, "Subject: Other\n\nText\n")
		n.file("<answer@example.net>", openGroup+","+otherGroup, strings.TrimPrefix(`
Subject: =?utf-8?Q?Re:_Tea_f=C3=BCr_alle?=
References: <question@example.net>
MIME-Version: 1.0
Content-Type: multipart/mixed; boundary=b

--b
Content-Type: text/plain; charset=iso-8859-1
Content-Transfer-Encoding: quoted-printable

> Which tea?
Gr=FCner.
--=20
J=FCrgen
--b
Content-Type: image/png
Content-Transfer-Encoding: base64
Content-Disposition: attachment; filename="tea.png"

iVBORw0KGgo=
--b--
`, "\n"))
		for _, path := range []string{byNumber(openGroup, 2), byNumber(otherGroup, 2), byID("<answer@example.net>")} {
			n.get(http.StatusOK, "", path).isExample(t, "article.json")
		}
		if question := n.article(byNumber(openGroup, 1)); question.Answers != nil || question.CanCancel {
			t.Errorf("an article that answers none and is not the reader's: %+v", question)
		}
		n.expect(http.StatusUnauthorized, "no_session", "GET", byNumber(openGroup, 2), "")
	})
}

// A hidden group is named only by the headers of the public article, as over
// NNRP. What is in hidden groups alone does not exist.
func TestHiddenGroupsStayHidden(t *testing.T) {
	testArticles(t, func(t *testing.T, n *newsstand) {
		const body = "MIME-Version: 1.0\nContent-Type: application/pdf\n\npdf\n"
		n.file("<secret@example.net>", hiddenGroup, "Subject: Secret\n"+body)
		n.file("<both@example.net>", openGroup+","+hiddenGroup, "Subject: Both\nFollowup-To: "+hiddenGroup+
			"\nReferences: <lost@example.net> <secret@example.net>\nXref: upstream.example "+hiddenGroup+":77\n "+openGroup+":78\n"+body)

		for _, path := range []string{
			byNumber(hiddenGroup, 1), byNumber(hiddenGroup, 2), byNumber("local.unknown", 1), byNumber(openGroup, 2), byID("<secret@example.net>"), byID("<unknown@example.net>"),
			byNumber(openGroup, 0), byNumber(openGroup, -1), readerapi.Prefix + "groups/" + openGroup + "/articles/one", byNumber(openGroup, 9) + "9999999999999999999", byID("secret"),
		} {
			want := n.get(http.StatusNotFound, "not_found", readerapi.Prefix+"nothing").text()
			tails := []string{""}
			if strings.Contains(path, "/groups/") {
				tails = append(tails, "/source", "/parts/1")
			}
			for _, tail := range tails {
				if got := n.get(http.StatusNotFound, "not_found", path+tail).text(); got != want {
					t.Errorf("%s answers %s", path+tail, got)
				}
			}
		}

		for _, path := range []string{byNumber(openGroup, 1), byID("<both@example.net>")} {
			got := n.article(path)
			if want := []membership{{openGroup, 1}}; !reflect.DeepEqual(got.Groups, want) {
				t.Errorf("%s: groups %v", path, got.Groups)
			}
			if got.header("Xref") != "news.example local.talk:1" {
				t.Errorf("%s: Xref %q", path, got.header("Xref"))
			}
			// The same as for a parent that never arrived.
			if got.Answers == nil || got.Answers.MessageID != "<secret@example.net>" || got.Answers.Groups == nil || len(got.Answers.Groups) != 0 {
				t.Errorf("%s: answers %+v", path, got.Answers)
			}
			if got.header("Newsgroups") != openGroup+","+hiddenGroup || got.header("Followup-To") != hiddenGroup {
				t.Errorf("%s: the article's own headers changed: %v", path, got.Headers)
			}
		}
		source := n.get(http.StatusOK, "", byNumber(openGroup, 1)+"/source").body
		if !strings.Contains(source, "\r\nXref: news.example local.talk:1\r\n\r\npdf\r\n") || strings.Contains(source, "77") || strings.Contains(source, "78") {
			t.Errorf("source:\n%s", source)
		}

		// The access to a group ends at once, also for a browser that asks
		// whether its copy is still good.
		tag := n.get(http.StatusOK, "", byNumber(openGroup, 1)).header.Get("ETag")
		var err error
		if n.settings.Catalogue, err = groups.NewCatalogue([]groups.Group{{Name: otherGroup}, {Name: hiddenGroup}}); err != nil {
			t.Fatal(err)
		}
		n.core.Publish(n.settings)
		n.get(http.StatusNotFound, "not_found", byNumber(openGroup, 1), "If-None-Match: "+tag)
		n.get(http.StatusNotFound, "not_found", byID("<both@example.net>"), "If-None-Match: "+tag)
	})
}

func TestAnArticleThatIsCancelledBetweenTwoCalls(t *testing.T) {
	testArticles(t, func(t *testing.T, n *newsstand) {
		n.file("<parent@example.net>", openGroup, "Subject: Parent\nMIME-Version: 1.0\nContent-Type: image/gif\n\nGIF89a\n")
		n.file("<child@example.net>", openGroup, "Subject: Child\nReferences: <parent@example.net>\n\nText\n")
		paths := []string{byNumber(openGroup, 1), byID("<parent@example.net>"), byNumber(openGroup, 1) + "/source", byNumber(openGroup, 1) + "/parts/1", byNumber(openGroup, 1) + "/parts/1?inline=1"}
		var tags []string
		for _, path := range paths {
			got := n.get(http.StatusOK, "", path)
			tags = append(tags, got.header.Get("ETag"))
			again := n.get(http.StatusNotModified, "", path, `If-None-Match: "other", W/`+got.header.Get("ETag"))
			if again.body != "" || again.header.Get("Cache-Control") != "private, no-cache" || again.header.Get("ETag") != got.header.Get("ETag") {
				t.Errorf("%s again: %s", path, again.text())
			}
			n.get(http.StatusOK, "", path, `If-None-Match: "other"`)
		}
		before := n.get(http.StatusOK, "", byNumber(openGroup, 2))
		if got := n.article(byNumber(openGroup, 2)).Answers; got == nil || !reflect.DeepEqual(got.Groups, []membership{{openGroup, 1}}) {
			t.Fatalf("answers %+v", got)
		}

		n.cancel("<parent@example.net>")
		for i, path := range paths {
			n.get(http.StatusNotFound, "not_found", path, "If-None-Match: "+tags[i])
		}
		// The answer to it has changed with it.
		n.get(http.StatusOK, "", byNumber(openGroup, 2), "If-None-Match: "+before.header.Get("ETag"))
		if got := n.article(byNumber(openGroup, 2)).Answers; got == nil || len(got.Groups) != 0 {
			t.Errorf("the cancelled parent is still there: %+v", got)
		}
	})
}

// An article is the reader's to cancel while gonn knows that the account
// posted it, as the cancel itself will need.
func TestOwnArticles(t *testing.T) {
	testArticles(t, func(t *testing.T, n *newsstand) {
		const header = "From: alice@example.net\r\nNewsgroups: local.talk\r\nSubject: Mine\r\nMessage-ID: <mine@example.net>\r\n\r\nText\r\n"
		if _, err := n.core.Post(t.Context(), n.identity(), reader.Post{Raw: []byte(header)}); err != nil {
			t.Fatal(err)
		}
		n.file("<forged@example.net>", openGroup, "Subject: Not hers\nSender: alice@example.net\n\nText\n")
		canCancel := func(number int, want bool) {
			t.Helper()
			if got := n.article(byNumber(openGroup, number)); got.CanCancel != want {
				t.Errorf("%s: canCancel = %v; want %v", got.MessageID, got.CanCancel, want)
			}
		}
		canCancel(1, true)
		canCancel(2, false)
		time.Sleep(ownerWindow)
		canCancel(1, false)
	})
}

var (
	png = "\x89PNG\r\n\x1a\n"
	// images holds the first bytes of each kind of image.
	images = map[string]string{
		"image/png": png, "image/jpeg": "\xff\xd8\xff\xe0", "image/gif": "GIF89a", "image/webp": "RIFF\x04\x00\x00\x00WEBPVP8 ",
	}
)

// attachment files an article that is one attachment, and returns its path.
func (n *newsstand) attachment(number int, mediaType, disposition, content string) string {
	n.t.Helper()
	n.file(fmt.Sprintf("<file%d@example.net>", number), openGroup, "Subject: File\nMIME-Version: 1.0\nContent-Type: "+mediaType+
		"\nContent-Disposition: "+disposition+"\nContent-Transfer-Encoding: base64\n\n"+base64.StdEncoding.EncodeToString([]byte(content))+"\n")
	parts := n.article(byNumber(openGroup, number)).Parts
	if len(parts) != 1 || parts[0].Kind != "attachment" || parts[0].Size != len(content) {
		n.t.Fatalf("parts %+v", parts)
	}
	return fmt.Sprintf("%s/parts/%d", byNumber(openGroup, number), parts[0].Number)
}

// checkData checks that a browser can take a reply only as data: it runs
// nothing, loads nothing, guesses no type and shows it on no other page.
func checkData(t *testing.T, what string, got reply) {
	t.Helper()
	for name, want := range map[string]string{
		"X-Content-Type-Options":       "nosniff",
		"Content-Security-Policy":      "default-src 'none'; sandbox; frame-ancestors 'none'",
		"Cross-Origin-Resource-Policy": "same-origin",
		"Cache-Control":                "private, no-cache",
	} {
		if values := got.header.Values(name); len(values) != 1 || values[0] != want {
			t.Errorf("%s: %s = %q; want %q", what, name, values, want)
		}
	}
}

// Whatever type an attachment claims, it goes out as bytes to save. Only an
// image whose bytes fit its type can be asked for to show.
func TestAttachmentsNeverRun(t *testing.T) {
	testArticles(t, func(t *testing.T, n *newsstand) {
		const script = "<script>alert(1)</script>"
		number := 0
		for _, c := range []struct {
			mediaType, content string
			shown              bool
		}{
			{"text/html", script, false},
			{"image/svg+xml", `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`, false},
			{"image/svg+xml", png, false},
			{"application/xhtml+xml", script, false},
			{"application/pdf", "%PDF-1.4", false},
			{"text/javascript", "alert(1)", false},
			{"image/png", images["image/png"] + script, true},
			{"IMAGE/JPEG", images["image/jpeg"], true},
			{"image/gif", images["image/gif"], true},
			{"image/webp", images["image/webp"], true},
			{"image/png", script, false},
			{"image/png", images["image/jpeg"], false},
			{"image/jpeg", "", false},
			{"image/bmp", "BM", false},
			{"application/octet-stream", png, false},
		} {
			number++
			what := fmt.Sprintf("%s with %.12q", c.mediaType, c.content)
			path := n.attachment(number, c.mediaType, `attachment; filename="a.html"`, c.content)
			got := n.get(http.StatusOK, "", path)
			checkData(t, what, got)
			if got.body != c.content || got.header.Get("Content-Type") != "application/octet-stream" ||
				got.header.Get("Content-Disposition") != `attachment; filename="a.html"` {
				t.Errorf("%s: %s", what, got.text())
			}
			if !c.shown {
				n.get(http.StatusBadRequest, "not_an_image", path+"?inline=1")
				continue
			}
			got = n.get(http.StatusOK, "", path+"?inline=1")
			checkData(t, what, got)
			if got.body != c.content || got.header.Get("Content-Type") != strings.ToLower(c.mediaType) ||
				got.header.Get("Content-Disposition") != `inline; filename="a.html"` {
				t.Errorf("%s inline: %s", what, got.text())
			}
		}
		for _, part := range []string{"0", "2", "99", "-1", "x", ""} {
			n.get(http.StatusNotFound, "not_found", byNumber(openGroup, 1)+"/parts/"+part)
		}
		n.file("<text@example.net>", openGroup, "Subject: Text\n\nText\n")
		n.get(http.StatusNotFound, "not_found", byNumber(openGroup, number+1)+"/parts/1")
	})
}

// The name of a download is the sender's text. It can change nothing but the
// name, and does not look like another.
func TestHostileFileNames(t *testing.T) {
	testArticles(t, func(t *testing.T, n *newsstand) {
		for i, c := range []struct{ parameter, header, name string }{
			{`filename="plain name.txt"`, `attachment; filename="plain name.txt"`, "plain name.txt"},
			{`filename="a\"; filename=\"b.exe"`, `attachment; filename="a_; filename=_b.exe"; filename*=UTF-8''a%22%3B%20filename%3D%22b.exe`, `a"; filename="b.exe`},
			{`filename*=utf-8''a%0D%0ASet-Cookie:%20x=1%00.txt`, "", ""},
			{`filename*=utf-8''Gr%C3%BC%C3%9Fe.txt`, `attachment; filename="Gr__e.txt"; filename*=UTF-8''Gr%C3%BC%C3%9Fe.txt`, "Grüße.txt"},
			{`filename="100%41.txt"`, `attachment; filename="100_41.txt"; filename*=UTF-8''100%2541.txt`, "100%41.txt"},
			{`filename*=utf-8''photo%E2%80%AEgpj.exe`, `attachment; filename="photogpj.exe"`, "photogpj.exe"},
			{`filename="../../etc/passwd"`, `attachment; filename="passwd"`, "passwd"},
			{`filename*=utf-8''%E2%80%AE..`, `attachment; filename="part-1"`, "part-1"},
			{`size=1`, `attachment; filename="part-1"`, "part-1"},
		} {
			got := n.get(http.StatusOK, "", n.attachment(i+1, "application/x-test", "attachment; "+c.parameter, "data"))
			value := got.header.Get("Content-Disposition")
			disposition, parameters, err := mime.ParseMediaType(value)
			if err != nil || disposition != "attachment" || len(parameters) != 1 {
				t.Errorf("%s: %q is %q %q, %v", c.parameter, value, disposition, parameters, err)
			}
			if strings.ContainsFunc(value, func(r rune) bool { return r < ' ' || r > '~' }) || len(got.cookies) != 0 {
				t.Errorf("%s: %s", c.parameter, got.text())
			}
			if c.header != "" && (value != c.header) {
				t.Errorf("%s: Content-Disposition %s; want %s", c.parameter, value, c.header)
			}
		}
	})
}

// The source is the article as NNRP gives it, and text whatever it holds.
func TestSource(t *testing.T) {
	testArticles(t, func(t *testing.T, n *newsstand) {
		const rest = "Subject: Raw\nMIME-Version: 1.0\nContent-Type: text/html; charset=utf-7\n\n<html><script>alert(1)</script> \xe4\n.dot\n"
		n.file("<raw@example.net>", openGroup, rest)
		got := n.get(http.StatusOK, "", byNumber(openGroup, 1)+"/source")
		checkData(t, "source", got)
		if got.header.Get("Content-Type") != "text/plain; charset=utf-8" {
			t.Errorf("Content-Type %q", got.header.Get("Content-Type"))
		}
		header, body, _ := strings.Cut(strings.ReplaceAll(rest, "\n", "\r\n"), "\r\n\r\n")
		if !strings.HasPrefix(got.body, "Path: news.example!") || !strings.HasSuffix(got.body, header+"\r\nXref: news.example local.talk:1\r\n\r\n"+body) {
			t.Errorf("source:\n%q", got.body)
		}

		article := n.get(http.StatusOK, "", byNumber(openGroup, 1))
		checkData(t, "article", article)
		if article.header.Get("Content-Type") != "application/json" || strings.Contains(article.body, "<") {
			t.Errorf("article: %s", article.text())
		}
		head := n.expect(http.StatusOK, "", "HEAD", byNumber(openGroup, 1)+"/source", "", n.cookie)
		if length := fmt.Sprint(len(got.body)); head.body != "" || head.header.Get("Content-Length") != length || got.header.Get("Content-Length") != length {
			t.Errorf("HEAD: %s", head.text())
		}
	})
}

// A Message-ID is one part of the path, so all that means something in a
// path or address is escaped.
func TestMessageIDsInThePath(t *testing.T) {
	testArticles(t, func(t *testing.T, n *newsstand) {
		for i, id := range []string{
			"<a/b@example.net>", "<a//b/./c@example.net>", "</@example.net>", "<50%25?x=1&y#z@example.net>", "<a+b'{|}~@example.net>", "<a@[192.0.2.1:/;,\"]>",
		} {
			n.file(id, openGroup, "Subject: Odd\n\nText\n")
			if got := n.article(byID(id)); got.MessageID != id || !reflect.DeepEqual(got.Groups, []membership{{openGroup, int64(i + 1)}}) {
				t.Errorf("%s: %+v", id, got)
			}
		}
		if got := n.article(byID("<a/b@example.net>") + "?charset=koi8-r"); got.MessageID != "<a/b@example.net>" {
			t.Errorf("with a question: %+v", got)
		}
	})
}

// The reader can name the character set of text that does not.
func TestAnotherCharacterSet(t *testing.T) {
	testArticles(t, func(t *testing.T, n *newsstand) {
		n.file("<koi@example.net>", openGroup, "Subject: \xf0\xd2\xc9\xd7\xc5\xd4\n\n\xf0\xd2\xc9\xd7\xc5\xd4\n")
		for _, path := range []string{byNumber(openGroup, 1), byID("<koi@example.net>")} {
			for charset, want := range map[string]string{"": "ðÒÉ×ÅÔ", "?charset=": "ðÒÉ×ÅÔ", "?charset=KOI8-R": "Привет"} {
				got := n.article(path + charset)
				if got.header("Subject") != want || len(got.Parts) != 1 || got.Parts[0].Text != want {
					t.Errorf("%s: %+v", charset, got)
				}
			}
			n.get(http.StatusBadRequest, "unknown_charset", path+"?charset=klingon")
		}
		part := n.attachment(2, "application/x-test", "attachment; filename=\"\xf0\xd2.txt\"", "data")
		if got := n.get(http.StatusOK, "", part+"?charset=koi8-r").header.Get("Content-Disposition"); !strings.HasSuffix(got, "filename*=UTF-8''%D0%9F%D1%80.txt") {
			t.Errorf("a file name in KOI8-R: %s", got)
		}
		n.get(http.StatusBadRequest, "unknown_charset", part+"?charset=klingon")

		n.file("<unknown@example.net>", openGroup, "Subject: Unknown\nMIME-Version: 1.0\nContent-Type: text/plain; charset=klingon\n\nText\n")
		if got := n.article(byNumber(openGroup, 3)); len(got.Parts) != 1 || got.Parts[0].UnknownCharset != "klingon" {
			t.Errorf("an article that names an unknown one: %+v", got)
		}
	})
}
