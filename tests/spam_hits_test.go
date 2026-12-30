package tests

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// spamReply has what the tests read of the replies of gonn spam list, show and
// test.
type spamReply struct {
	Found  int    `json:"found"`
	Result string `json:"result"`
	Known  bool   `json:"known"`
	Hits   []struct {
		MessageID string  `json:"message_id"`
		Check     string  `json:"check"`
		Rule      string  `json:"rule"`
		Count     int     `json:"count"`
		Action    string  `json:"action"`
		Result    string  `json:"result"`
		Peer      string  `json:"peer"`
		Earlier   int     `json:"earlier"`
		Subject   *string `json:"subject"`
		// Unreadable is set by spam list.
		Unreadable bool `json:"unreadable"`
	} `json:"hits"`
	// Unreadable is set by spam show.
	Unreadable bool `json:"unreadable"`
	Article    *struct {
		Text string `json:"text"`
	} `json:"article"`
}

// Every check and rule goes from an article to the list, and to the answer about
// that article. The list survives a restart.
func TestSpamHits(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(func() { stop() })
	configureIHAVEPeer(t, binary, site)
	gonn := func(args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, site, true, args...)
	}
	reply := func(args ...string) (reply spamReply) {
		t.Helper()
		if err := json.Unmarshal([]byte(gonn(append(args, "--output", "json")...)), &reply); err != nil {
			t.Fatal(err)
		}
		return reply
	}
	in, reader := dialIHAVEPeer(t, binary, site)
	defer in.Close()
	send := func(id, newsgroups, header, body string) {
		t.Helper()
		offerArticle(t, in, reader, id, ihaveArticle(id, newsgroups, time.Now(), header, body), 235)
	}

	if out := gonn("spam", "list"); out != "there are no hits\n" {
		t.Errorf("an empty list: %q", out)
	}
	gonn("group", "add", "local.a")
	for _, limit := range []string{"crosspost", "body", "sender", "host"} {
		gonn("config", "set", "spam."+limit+"-limit", "1")
	}
	gonn("spam", "rule", "add", "casino", "--field", "body", "--pattern", "casino", "--action", "drop", "--yes")
	const author = "Injection-Info: news.example; posting-account=\"joe\"\r\n"
	const words = "Buy these wonderful watches today, they are cheaper than anywhere else!\r\n"
	send("<body1@x.example>", "local.a", "", words)
	send("<body2@x.example>", "local.a", "", words+words)
	send("<body3@x.example>", "local.a", "", words+"\r\n")
	send("<host1@x.example>", "local.a", author, "1\r\n2\r\n3\r\n4\r\n")
	send("<host2@x.example>", "local.a", author, "4\r\n3\r\n2\r\n1\r\n")
	send("<many@x.example>", "local.a,local.b", "", strings.Repeat("\r\n", 7))
	send("<yenc@x.example>", "local.a", "", "=ybegin line=128 size=3 name=a.bin\r\nabc\r\n=yend size=3\r\n")
	send("<casino@x.example>", "local.a", "", "\x1b[31mOur casino\x1b]0;title\x07\r\n"+strings.Repeat("spam spam\r\n", 100))

	list := reply("spam", "list")
	hits := map[string]string{}
	for _, hit := range list.Hits {
		if hit.Peer != "upstream" || hit.Subject == nil || *hit.Subject == "" {
			t.Errorf("a hit: %+v", hit)
		}
		hits[hit.MessageID] += fmt.Sprintf("%s%s %d %s %s;", hit.Check, hit.Rule, hit.Count, hit.Action, hit.Result)
	}
	if list.Found != 7 || list.Hits[0].MessageID != "<casino@x.example>" {
		t.Errorf("the list: %+v", list)
	}
	for id, want := range map[string]string{
		"<body3@x.example>":  "sender 2 report accepted;body 2 report accepted;",
		"<host2@x.example>":  "host 2 report accepted;sender 2 report accepted;",
		"<many@x.example>":   "crosspost 2 report accepted;",
		"<yenc@x.example>":   "binary 0 report accepted;",
		"<casino@x.example>": "rulecasino 0 drop dropped;",
	} {
		if hits[id] != want {
			t.Errorf("%s: %q; want %q", id, hits[id], want)
		}
	}
	for flags, want := range map[string]int{
		"--check body": 1, "--check rule": 1, "--rule casino": 1, "--rule other": 0, "--peer upstream": 7, "--peer other": 0, "--account alice": 0,
		"--check sender --peer upstream": 2,
	} {
		if got := reply(append([]string{"spam", "list"}, strings.Fields(flags)...)...); got.Found != want || len(got.Hits) != want {
			t.Errorf("%s: %+v; want %d hits", flags, got, want)
		}
	}
	out := regexp.MustCompile(`\d{4}-\d\d-\d\d \d\d:\d\d:\d\d`).ReplaceAllString(gonn("spam", "list", "--limit", "2"), "0000-00-00 00:00:00")
	if want := `TIME                 CHECK        COUNT  ACTION  ARTICLE   FROM           MESSAGE-ID          SENDER                       SUBJECT
0000-00-00 00:00:00  rule casino  -      drop    dropped   peer upstream  <casino@x.example>  Poster <poster@example.net>  Fixture
0000-00-00 00:00:00  binary       -      report  accepted  peer upstream  <yenc@x.example>    Poster <poster@example.net>  Fixture
5 more hits; --limit 0 lists all
`; out != want {
		t.Errorf("list printed\n%s\nwant\n%s", out, want)
	}
	for want, args := range map[string][]string{
		"the checks are crosspost, binary": {"--check", "other"}, "--limit must be 0 or more": {"--limit", "-1"},
	} {
		if out := controlTestCommand(t, binary, site, false, append([]string{"spam", "list"}, args...)...); !strings.Contains(out, want) {
			t.Errorf("list %q: %s", args, out)
		}
	}

	// One article, with all that a stranger can put in it.
	short, full := gonn("spam", "show", "<casino@x.example>"), gonn("spam", "show", "<casino@x.example>", "--full")
	for _, want := range []string{"<casino@x.example>: dropped, with a copy in the group spam\n", "rule casino", "\nSubject: Fixture\n", "\n[31mOur casino]0;title\n", "more bytes; --full shows all]\n"} {
		if !strings.Contains(short, want) {
			t.Errorf("show lacks %q:\n%q", want, short)
		}
	}
	if strings.ContainsAny(full, "\x1b\x07") || strings.Count(full, "spam spam\n") != 100 || strings.Contains(full, "--full") {
		t.Errorf("show --full:\n%q", full)
	}
	if got := reply("spam", "show", "<casino@x.example>"); got.Result != "dropped" || !got.Known || got.Article == nil || strings.Count(got.Article.Text, "\n") != 101 {
		t.Errorf("show: %+v", got)
	}
	if out := gonn("spam", "show", "<body1@x.example>"); !strings.HasPrefix(out, "<body1@x.example>: accepted, and is in local.a\nthe spam filter has no hits") {
		t.Errorf("show without a hit:\n%s", out)
	}
	if out := gonn("spam", "show", "<never@x.example>"); !strings.Contains(out, "gonn does not know this Message-ID") {
		t.Errorf("show of an unknown article:\n%s", out)
	}

	// A test counts nothing, neither for a check nor for a rule.
	file := filepath.Join(t.TempDir(), "article")
	text := strings.ReplaceAll(ihaveArticle("<file@x.example>", "local.a", time.Now(), "", words+"casino\r\n"), "\r\n", "\n")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if got := reply("spam", "test", "<body3@x.example>"); got.Result != "accepted" || len(got.Hits) != 2 || got.Hits[0].Check != "body" || got.Hits[0].Count != 3 {
			t.Errorf("test of a stored article: %+v", got)
		}
		if out := gonn("spam", "test", file); !strings.HasPrefix(out, "would be dropped\n") || !strings.Contains(out, "rule casino") {
			t.Errorf("test of a file:\n%s", out)
		}
	}
	if out := controlTestCommand(t, binary, site, false, "spam", "test", "<never@x.example>"); !strings.Contains(out, "is not here") {
		t.Errorf("test of an unknown article: %s", out)
	}
	if out := gonn("spam", "rule", "list", "--output", "json"); !strings.Contains(out, `"hits": 1,`) {
		t.Errorf("the tests counted for the rule:\n%s", out)
	}
	if got := reply("spam", "list"); got.Found != 7 {
		t.Errorf("the tests are in the list: %+v", got)
	}

	// An article that is gone leaves its hits, without the sender and the subject.
	send("<cancel@x.example>", "local.a", "Control: cancel <yenc@x.example>\r\n", "cancel\r\n")
	if out := gonn("spam", "list", "--check", "binary"); !strings.Contains(out, "<yenc@x.example>  (gone)  (gone)\n") {
		t.Errorf("list of an article that is gone:\n%s", out)
	}
	if out := gonn("spam", "show", "<yenc@x.example>"); !strings.HasPrefix(out, "<yenc@x.example>: accepted, but not here any more\n") {
		t.Errorf("show of an article that is gone:\n%s", out)
	}
	gonn("config", "set", "metrics.address", "127.0.0.1:0")
	gonn("config", "set", "metrics.enabled", "true")
	metrics := httpGet(t, "http://"+transitTestAddress(t, gonn("stats"), "metrics HTTP")+"/metrics")
	for _, want := range []string{
		`gonn_spam_hits_total{check="sender",action="report"} 2`, `gonn_spam_hits_total{check="rule",action="drop"} 1`,
		`gonn_spam_peer_hits_total{peer="upstream",action="report"} 6`, `gonn_spam_peer_hits_total{peer="upstream",action="drop"} 1`,
		`gonn_spam_rule_hits_total{rule="casino"} 1`, `gonn_spam_check_seconds_count 9`, `gonn_spam_keys{check="host"} 1`,
	} {
		if !strings.Contains(metrics, "\n"+want+"\n") {
			t.Errorf("the metrics lack %s:\n%s", want, metrics)
		}
	}
	status := gonn("spam", "status", "--output", "json")
	if !strings.Contains(status, `"rule_hits": {
    "last_day": 1,
    "last_week": 1,
    "dropped_last_day": 1,
    "dropped_last_week": 1
  }`) {
		t.Errorf("status:\n%s", status)
	}
	// The browser has the same, and the overview tells of the floods.
	kris := openAdminApp(t, binary, site)
	for path, wants := range map[string][]string{
		"spam":      {`"floods":{"running":4,"largest":[{"check":"`, `"peer":"upstream","account":""`, `"most_hits":["casino"]`, `"peers":[{"name":"upstream","reported":6,"dropped":1}]`},
		"attention": {`"name":"spam-flood"`, "4 floods of spam run."},
	} {
		got := kris.call(200, "GET", "/admin/api/"+path, "")
		for _, want := range wants {
			if !strings.Contains(got, want) {
				t.Errorf("GET /%s lacks %s:\n%s", path, want, got)
			}
		}
	}
	checkSpamOnTheWeb(t, kris, gonn, send, func(id, raw string) { offerArticle(t, in, reader, id, raw, 235) })
	before := reply("spam", "list")
	status = gonn("spam", "status", "--output", "json")
	stop()
	stop = sync.OnceFunc(startControlTestDaemon(t, binary, site))
	if after := reply("spam", "list"); fmt.Sprint(after.Found, len(after.Hits), after.Hits[0].MessageID) != fmt.Sprint(before.Found, len(before.Hits), before.Hits[0].MessageID) {
		t.Errorf("after a restart: %+v; want %+v", after, before)
	}
	// The floods begin again, and so do the numbers for each peer.
	settings, _, _ := strings.Cut(status, `"floods"`)
	if after := gonn("spam", "status", "--output", "json"); !strings.HasPrefix(after, settings+`"floods": {
    "running": 0,`) {
		t.Errorf("status after a restart:\n%s\nwant no floods and\n%s", after, settings)
	}
}

// The hits of a post have the name of the account. A refused post is in the list,
// and gonn says that it kept nothing of it.
func TestSpamHitsOfPosts(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	t.Cleanup(startControlTestDaemon(t, binary, site))
	gonn := func(args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, site, true, args...)
	}
	gonn("group", "add", "local.carried")
	gonn("config", "set", "reader.enabled", "true")
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-reader\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gonn("reader", "add", "alice", "--groups", "local.carried", "--password-file", secret)
	gonn("spam", "rule", "add", "casino", "--field", "body", "--pattern", "casino")
	conn, reader := connectReaderFixture(t, site, transitTestAddress(t, gonn("stats"), "NNTP implicit TLS"), false)
	defer conn.Close()
	readerFixtureAuth(t, conn, reader, "alice", "fixture-reader", 281)

	awaitReply(t, startPost(t, conn, reader, readerPostText("<out@gonn>", "", "Our casino")), "240")
	gonn("spam", "rule", "set", "casino", "--action", "drop", "--yes")
	awaitReply(t, startPost(t, conn, reader, readerPostText("<refused@gonn>", "", "Our casino")), "441")

	list := gonn("spam", "list", "--account", "alice")
	if !regexp.MustCompile(`rule casino +- +drop +refused +account alice +<refused@gonn> +\(gone\)`).MatchString(list) ||
		!regexp.MustCompile(`rule casino +- +report +accepted +account alice +<out@gonn> `).MatchString(list) {
		t.Errorf("the list:\n%s", list)
	}
	if out := gonn("spam", "show", "<refused@gonn>"); !strings.HasPrefix(out, "<refused@gonn>: refused when a reader posted it; no copy is kept\n") {
		t.Errorf("show:\n%s", out)
	}

	// An article that the disk does not give does not hide the others.
	buffer := filepath.Join(site, "storage", "default.cycbuff")
	info, err := os.Stat(buffer)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(buffer, 3*4096); err != nil {
		t.Fatal(err)
	}
	list = gonn("spam", "list")
	if !regexp.MustCompile(`<refused@gonn> +\(gone\) +\(gone\)\n`).MatchString(list) ||
		!regexp.MustCompile(`<out@gonn> +\(unreadable\) +\(unreadable\)\n`).MatchString(list) {
		t.Errorf("the list with an unreadable article:\n%s", list)
	}
	if out := gonn("spam", "show", "<out@gonn>"); !strings.HasPrefix(out, "<out@gonn>: accepted, and is in local.carried, but cannot be read\n") || !strings.Contains(out, "rule casino") {
		t.Errorf("show of an unreadable article:\n%s", out)
	}
	var reply spamReply
	if err := json.Unmarshal([]byte(gonn("spam", "list", "--output", "json")), &reply); err != nil || len(reply.Hits) != 2 || reply.Hits[0].Unreadable || !reply.Hits[1].Unreadable || reply.Hits[1].Subject != nil {
		t.Errorf("the list in JSON: %+v, %v", reply, err)
	}
	kris := openAdminApp(t, binary, site)
	if article := sameFate(t, kris, gonn, "<out@gonn>", "accepted, and is in local.carried, but cannot be read"); !article.Unreadable || article.Article != nil || article.Hits[0].Account != "alice" {
		t.Errorf("an unreadable article in the browser: %+v", article)
	}
	sameFate(t, kris, gonn, "<refused@gonn>", "refused when a reader posted it; no copy is kept")
	reply = spamReply{}
	if err := json.Unmarshal([]byte(gonn("spam", "show", "<out@gonn>", "--output", "json")), &reply); err != nil || !reply.Unreadable || reply.Article != nil {
		t.Errorf("show in JSON: %+v, %v", reply, err)
	}
	if out := controlTestCommand(t, binary, site, false, "spam", "test", "<out@gonn>"); !strings.Contains(out, "the article cannot be read") {
		t.Errorf("test of an unreadable article: %s", out)
	}
	if err := os.Truncate(buffer, info.Size()); err != nil {
		t.Fatal(err)
	}
}
