package tests

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// webDevice is a browser with the web newsreader, apart from the app.
type webDevice struct {
	s      *syncRoundSite
	client *http.Client
	base   string
	cookie string
}

// offerWebReaders switches the web newsreader on.
func (s *syncRoundSite) offerWebReaders() {
	s.t.Helper()
	s.control("config", "set", "web.address", "127.0.0.1:0")
	s.control("config", "set", "web.readers", "true")
	s.control("config", "set", "web.enabled", "true")
}

func (s *syncRoundSite) webDevice() *webDevice {
	s.t.Helper()
	transport := &http.Transport{TLSClientConfig: transitTestCertificate(s.t, s.site), DisableKeepAlives: true}
	d := &webDevice{s: s, client: &http.Client{Transport: transport, Timeout: daemonGuard()}}
	d.locate()
	return d
}

// locate finds the daemon, whose port is another one after a restart.
func (d *webDevice) locate() {
	d.s.t.Helper()
	d.base = "https://" + transitTestAddress(d.s.t, d.s.control("stats"), "management HTTPS") + "/readers/api/v1/"
}

// call sends a request, keeps the cookie of the answer, and returns its
// body.
func (d *webDevice) call(want int, method, path, body string) string {
	t := d.s.t
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), method, d.base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	if d.cookie != "" {
		r.Header.Set("Cookie", d.cookie)
	}
	resp, err := d.client.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	text, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != want {
		t.Fatalf("%s %s = %d %s, %v; want %d", method, path, resp.StatusCode, text, err, want)
	}
	for _, set := range resp.Cookies() {
		d.cookie = set.Name + "=" + set.Value
	}
	return string(text)
}

func (d *webDevice) login(password string, want int) {
	d.s.t.Helper()
	d.call(want, "POST", "session", `{"username":"reader-fixture","password":"`+password+`"}`)
}

// state is what a user sees when he comes back: the unread counts, the menu
// of local.carried as numbers with their state, and the articles for later.
func (d *webDevice) state() string {
	d.s.t.Helper()
	var all struct {
		Groups []struct {
			Name   string
			Unread int
		}
		Threads []struct {
			Subject  string
			Articles []struct {
				Number int
				State  string
			}
		}
		Articles []struct {
			Group  string
			Number int
		}
	}
	for _, path := range []string{"groups", "groups/local.carried/menu", "later"} {
		if err := json.Unmarshal([]byte(d.call(http.StatusOK, "GET", path, "")), &all); err != nil {
			d.s.t.Fatal(err)
		}
	}
	return fmt.Sprintf("groups %v, menu %v, later %v", all.Groups, all.Threads, all.Articles)
}

// A whole visit of the web newsreader, with articles from a peer: what one
// device changes, another one sees, and both do after a restart, without
// another login.
func TestWebReaderVisit(t *testing.T) {
	t.Parallel()
	s := newSyncRoundSite(t)
	s.control("group", "add", "local.other")
	s.control("reader", "groups", "reader-fixture", "local.*")
	s.offerWebReaders()

	const image = "\x89PNG\r\n\x1a\n"
	conn, reader := dialIHAVEPeer(t, s.binary, s.site)
	defer conn.Close()
	for _, a := range []struct{ id, groups, subject, extra, body string }{
		{"<tea@example.net>", "local.carried", "Tea", "", "Which tea?\r\n"},
		{"<green@example.net>", "local.carried,local.other", "Re: Tea", "References: <tea@example.net>\r\n",
			"--b\r\n\r\nGreen.\r\n--b\r\nContent-Type: image/png\r\nContent-Transfer-Encoding: base64\r\n" +
				"Content-Disposition: attachment; filename=tea.png\r\n\r\n" + base64.StdEncoding.EncodeToString([]byte(image)) + "\r\n--b--\r\n"},
		{"<long@example.net>", "local.carried", "Long", "", "A long text.\r\n"},
		{"<new@example.net>", "local.carried", "New", "", "News.\r\n"},
	} {
		raw := strings.Replace(ihaveArticle(a.id, a.groups, time.Now(), a.extra, a.body), "Subject: Fixture", "Subject: "+a.subject, 1)
		if strings.HasPrefix(a.body, "--b") {
			raw = strings.Replace(raw, "text/plain; charset=UTF-8", "multipart/mixed; boundary=b", 1)
		}
		offerArticle(t, conn, reader, a.id, raw, 235)
	}

	phone := s.webDevice()
	phone.login("fixture-reader", http.StatusOK)
	if files, err := filepath.Glob(filepath.Join(s.site, "storage", "users", "*.sqlite")); err != nil || len(files) != 1 {
		t.Fatalf("databases in storage/users after the first login: %v, %v; want one", files, err)
	}
	var present struct{ Version string }
	if err := json.Unmarshal([]byte(phone.call(http.StatusOK, "GET", "groups", "")), &present); err != nil {
		t.Fatal(err)
	}
	phone.call(http.StatusOK, "PUT", "subscriptions", `{"version":"`+present.Version+`","groups":["local.other","local.carried"]}`)
	want := "groups [{local.other 1} {local.carried 4}], menu [{Tea [{1 unread} {2 unread}]} {Long [{3 unread}]} {New [{4 unread}]}], later []"
	if got := phone.state(); got != want {
		t.Fatalf("before reading: %s; want %s", got, want)
	}

	phone.call(http.StatusOK, "POST", "marks", `{"group":"local.carried","selected":[2],"later":[3]}`)
	var article struct {
		Groups []struct{ Group string }
		Parts  []struct {
			Kind, Text, Name string
			Number           int
		}
	}
	if err := json.Unmarshal([]byte(phone.call(http.StatusOK, "GET", "groups/local.carried/articles/2", "")), &article); err != nil {
		t.Fatal(err)
	}
	if len(article.Groups) != 2 || len(article.Parts) != 2 || article.Parts[0].Text != "Green." || article.Parts[1].Name != "tea.png" {
		t.Fatalf("the article: %+v", article)
	}
	if got := phone.call(http.StatusOK, "GET", fmt.Sprintf("groups/local.carried/articles/2/parts/%d", article.Parts[1].Number), ""); got != image {
		t.Fatalf("the attachment: %q", got)
	}
	marked := phone.call(http.StatusOK, "POST", "marks", `{"group":"local.carried","read":[[1,2]]}`)
	if want := `{"groups":[{"name":"local.carried","unread":2},{"name":"local.other","unread":0}]}` + "\n"; marked != want {
		t.Fatalf("marks: %s; want %s", marked, want)
	}

	// The operator sees the visit in the statistics.
	stats := s.control("stats")
	for _, want := range []string{
		"web reader requests failed: 0\n", "web reader requests running: 0\n", "web reader sessions active: 1\n", "web reader databases open: 1\n",
	} {
		if !strings.Contains(stats, want) {
			t.Errorf("stats lack %q:\n%s", want, stats)
		}
	}

	laptop := s.webDevice()
	laptop.login("fixture-reader", http.StatusOK)
	want = "groups [{local.other 0} {local.carried 2}], menu [{Long [{3 later}]} {New [{4 unread}]}], later [{local.carried 3}]"
	for _, when := range []string{"before", "after"} {
		for name, device := range map[string]*webDevice{"phone": phone, "laptop": laptop} {
			if got := device.state(); got != want {
				t.Errorf("the %s %s a restart: %s; want %s", name, when, got, want)
			}
		}
		if when == "before" {
			s.restart()
			phone.locate()
			laptop.base = phone.base
		}
	}
}
