package tests

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"math/rand/v2"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// TestMenuLoad measures how long the web newsreader waits for a menu. It
// feeds a real daemon over TLS as a peer would, marks articles read over
// HTTPS, and gets menus over HTTPS: with the files in the system's file cache,
// and from a daemon that has just started, with none of them there. It runs only when GONN_MENU_ARTICLES is
// set, for example:
//
//	GONN_MENU_ARTICLES=100000 go test -mod=vendor -run 'TestMenuLoad$' -v ./tests
//
// GONN_MENU_ARTICLES is the size of the group, at least 100,000.
// GONN_MENU_OTHERS is how many articles of other groups arrive with each of
// the group's (default 4), so that the group's are not side by side on disk.
// GONN_MENU_ROUNDS is how often each case is measured (default 10); with 20
// users at once, a third as often, which still makes more menus.
//
// GONN_LOAD_PREFILL and GONN_LOAD_BINARY work as for TestTransitLoad, and the
// daemon inherits the GONN_* runtime settings.
func TestMenuLoad(t *testing.T) {
	size := loadSetting(t, "GONN_MENU_ARTICLES", 0)
	if size == 0 {
		t.Skip("set GONN_MENU_ARTICLES to run the load test of the menu")
	}
	const largest, users = 5000, 20
	if size < largest*users {
		t.Fatalf("GONN_MENU_ARTICLES must be at least %d, %d for each user", largest*users, largest)
	}
	others, rounds := loadSetting(t, "GONN_MENU_OTHERS", 4), loadSetting(t, "GONN_MENU_ROUNDS", 10)
	s := startMenuLoad(t, size*(1+others)+2*largest)
	s.feed(menuLoadArticles(size, others, largest))
	for i := range users {
		s.login(i)
	}

	// newest leaves the newest n articles of the group unread.
	newest := func(n int) func(int) string {
		return func(int) string { return fmt.Sprintf(`"read":[[1,%d]],"unread":[[%d,%d]]`, size, size-n+1, size) }
	}
	var scattered []string
	for i := range largest {
		scattered = append(scattered, strconv.Itoa((i+1)*(size/largest)))
	}
	cases := []struct {
		name, group string
		unread      int
		users       []int
		marks       func(user int) string
	}{
		{"the newest 5,000", menuLoadGroup, largest, []int{1, users}, newest(largest)},
		{"the newest 1,000", menuLoadGroup, 1000, []int{1, users}, newest(1000)},
		{"5,000, for each user others", menuLoadGroup, largest, []int{users}, func(user int) string {
			return fmt.Sprintf(`"read":[[1,%d]],"unread":[[%d,%d]]`, size, user*largest+1, (user+1)*largest)
		}},
		{fmt.Sprintf("5,000, one in %d", size/largest), menuLoadGroup, largest, []int{1, users}, func(int) string {
			return fmt.Sprintf(`"read":[[1,%d]],"unread":[%s]`, size, strings.Join(scattered, ","))
		}},
		{"5,000 replies to 5,000 read ones", menuLoadReplies, largest, []int{1, users}, func(int) string {
			return fmt.Sprintf(`"read":[[1,%d]]`, largest)
		}},
	}
	// All warm ones come first, from the daemon that has filed the articles.
	// The cold ones restart it.
	for _, cold := range []bool{false, true} {
		for _, c := range cases {
			for user := range slices.Max(c.users) {
				s.request(user, "POST", "marks", `{"group":"`+c.group+`",`+c.marks(user)+`}`)
			}
			for _, atOnce := range c.users {
				s.measure(c.name, c.group, c.unread, atOnce, rounds, cold)
			}
		}
	}
	t.Logf("\n%s", s.table.String())
}

const (
	menuLoadGroup   = "local.menu"
	menuLoadReplies = "local.menu.replies"
	menuLoadOther   = "local.menu.other"
)

// menuLoad is a daemon with the web newsreader switched on.
type menuLoad struct {
	t            *testing.T
	binary, site string
	process      *os.Process
	stopped      <-chan error
	log          bytes.Buffer
	base         string
	clients      []*http.Client
	cookies      []string
	table        strings.Builder
}

// startMenuLoad starts a daemon with room for articles of menuLoadArticle.
func startMenuLoad(t *testing.T, articles int) *menuLoad {
	t.Helper()
	s := &menuLoad{t: t, binary: loadBinary(t), site: shortControlTestDir(t)}
	initLoadSite(t, s.binary, s.site, os.Getenv("GONN_LOAD_PREFILL"))
	s.start()
	t.Cleanup(func() {
		s.stop()
		if t.Failed() {
			t.Logf("log of the daemon:\n%s", &s.log)
		}
	})
	configureIHAVEPeer(t, s.binary, s.site)
	for _, name := range []string{menuLoadGroup, menuLoadReplies, menuLoadOther} {
		s.control("group", "add", name)
	}
	for _, setting := range [][2]string{{"web.address", "127.0.0.1:0"}, {"web.readers", "true"}, {"web.enabled", "true"}} {
		s.control("config", "set", setting[0], setting[1])
	}
	s.findBase()
	s.control("storage", "buffer", "add", "load", "--size", fmt.Sprintf("%dMiB", 64+articles*6/1024))
	s.control("storage", "rule", "set", "all", "--groups", "*", "--to", "load")
	s.control("storage", "sync")
	s.table.WriteString("| Unread articles | Users at once | File cache | Median | Slowest | Menus | Read from disk for each | Load average |\n|---|---|---|---|---|---|---|---|\n")
	return s
}

func (s *menuLoad) findBase() {
	s.t.Helper()
	s.base = "https://" + transitTestAddress(s.t, s.control("stats"), "management HTTPS") + "/readers/api/v1/"
}

// start keeps the daemon's log for a failure, since it starts very often.
func (s *menuLoad) start() {
	s.t.Helper()
	s.process, s.stopped = startLoggedControlTestProcess(s.t, s.binary, s.site, &s.log)
}

func (s *menuLoad) stop() {
	_ = s.process.Signal(syscall.SIGTERM)
	if err := <-s.stopped; err != nil {
		s.t.Errorf("stop gonn: %v", err)
	}
}

func (s *menuLoad) control(args ...string) string {
	s.t.Helper()
	return controlTestCommand(s.t, s.binary, s.site, true, args...)
}

// feed sends the articles over eight connections, so their numbers nearly
// follow their order.
func (s *menuLoad) feed(articles []menuLoadArticle) {
	s.t.Helper()
	const conns = 8
	began := time.Now()
	var wait sync.WaitGroup
	for c := range conns {
		conn, reader := dialIHAVEPeer(s.t, s.binary, s.site)
		defer conn.Close()
		if err := conn.SetDeadline(time.Time{}); err != nil {
			s.t.Fatal(err)
		}
		writeStreamingTestCommands(s.t, conn, "MODE STREAM\r\n")
		expectNNTPResponse(s.t, reader, 203)
		wait.Go(func() {
			out := bufio.NewWriterSize(conn, 256<<10)
			for i := c; i < len(articles); i += conns {
				_, _ = out.WriteString(streamingTestArticle(articles[i].id, articles[i].text(articles, i, began)))
			}
			_ = out.Flush()
		})
		wait.Go(func() {
			for i := c; i < len(articles); i += conns {
				line, err := reader.ReadString('\n')
				if err != nil || !strings.HasPrefix(line, "239 ") {
					s.t.Errorf("article %d: %q, %v", i, line, err)
					_ = conn.Close()
					return
				}
			}
		})
	}
	wait.Wait()
	if s.t.Failed() {
		s.t.FailNow()
	}
	size := 0
	for i := 0; i < len(articles); i += 100 {
		size += len(articles[i].text(articles, i, began))
	}
	s.t.Logf("fed %d articles of %d bytes on average in %v", len(articles), size/((len(articles)+99)/100), time.Since(began).Round(time.Second))
	s.control("storage", "sync")
}

// login makes an account and logs it in. Each user has a connection of his own.
func (s *menuLoad) login(user int) {
	s.t.Helper()
	name := fmt.Sprintf("user%d", user)
	password := filepath.Join(s.t.TempDir(), "password")
	if err := os.WriteFile(password, []byte("fixture-reader\n"), 0600); err != nil {
		s.t.Fatal(err)
	}
	s.control("reader", "add", name, "--groups", "local.*", "--password-file", password)
	s.clients = append(s.clients, &http.Client{Timeout: time.Minute, Transport: &http.Transport{
		TLSClientConfig: transitTestCertificate(s.t, s.site), ForceAttemptHTTP2: true,
	}})
	s.t.Cleanup(s.clients[user].CloseIdleConnections)
	s.cookies = append(s.cookies, "")
	s.request(user, "POST", "session", `{"username":"`+name+`","password":"fixture-reader"}`)
}

// request sends a request of a user and returns the body of the answer.
func (s *menuLoad) request(user int, method, path, body string) []byte {
	answer, err := s.try(user, method, path, body)
	if err != nil {
		s.t.Fatal(err)
	}
	return answer
}

func (s *menuLoad) try(user int, method, path, body string) ([]byte, error) {
	r, err := http.NewRequestWithContext(s.t.Context(), method, s.base+path, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	if s.cookies[user] != "" {
		r.Header.Set("Cookie", s.cookies[user])
	}
	resp, err := s.clients[user].Do(r)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s %s: %d %.300s", method, path, resp.StatusCode, answer)
	}
	for _, set := range resp.Cookies() {
		s.cookies[user] = set.Name + "=" + set.Value
	}
	return answer, nil
}

// measure adds a line to the table: the time from sending the request to the
// end of the answer, as each of the users sees it who ask at the same moment.
func (s *menuLoad) measure(name, group string, unread, atOnce, rounds int, cold bool) {
	s.t.Helper()
	if atOnce > 1 {
		rounds = max(rounds/3, 1)
	}
	menu := "groups/" + group + "/menu"
	// The first round fills the file cache and is not counted.
	s.round(menu, unread, atOnce)
	var times []time.Duration
	var fromDisk uint64
	failed := 0
	began := loadAverage(s.t)
	for range rounds {
		if cold {
			s.startCold(atOnce)
		}
		before := s.diskBytes()
		took, unanswered := s.round(menu, unread, atOnce)
		times, failed = append(times, took...), failed+unanswered
		fromDisk += s.diskBytes() - before
	}
	slices.Sort(times)
	menus := strconv.Itoa(len(times))
	if failed > 0 {
		menus += fmt.Sprintf(", %d without an answer", failed)
	}
	cache := map[bool]string{false: "warm", true: "cold"}[cold]
	line := fmt.Sprintf("| %s | %d | %s | %d ms | %d ms | %s | %.1f MB | %s to %s |\n", name, atOnce, cache,
		times[len(times)/2].Milliseconds(), times[len(times)-1].Milliseconds(), menus,
		float64(fromDisk)/1e6/float64(len(times)), began, loadAverage(s.t))
	s.t.Log(strings.TrimSpace(line))
	s.table.WriteString(line)
}

// round gets one menu for each of the first users at the same moment. It
// returns the times, and how many requests ended without a whole answer, as
// they do when the daemon's limit for writing one has passed. Their times
// count too.
func (s *menuLoad) round(path string, unread, atOnce int) (times []time.Duration, failed int) {
	s.t.Helper()
	times = make([]time.Duration, atOnce)
	failures, wrong := make([]error, atOnce), make([]error, atOnce)
	start := make(chan struct{})
	var wait sync.WaitGroup
	for user := range atOnce {
		wait.Go(func() {
			<-start
			began := time.Now()
			answer, err := s.try(user, "GET", path, "")
			times[user] = time.Since(began)
			shown := bytes.Count(answer, []byte(`"state":"unread"`))
			switch {
			case err != nil:
				failures[user] = err
			case shown != unread:
				wrong[user] = fmt.Errorf("a menu with %d articles, want %d", shown, unread)
			case user == 0 && !json.Valid(answer):
				wrong[user] = fmt.Errorf("the menu is not valid: %.300s", answer)
			}
		})
	}
	close(start)
	wait.Wait()
	for user := range atOnce {
		if wrong[user] != nil {
			s.t.Fatal(wrong[user])
		}
		if failures[user] != nil {
			failed++
			s.t.Log(failures[user])
		}
	}
	return times, failed
}

func (s *menuLoad) diskBytes() uint64 {
	s.t.Helper()
	read, err := diskBytesRead(s.process.Pid)
	if err != nil {
		s.t.Fatal(err)
	}
	return read
}

// startCold restarts the daemon, which forgets what it keeps in memory, and
// then drops the site's files from the file cache. The first users connect
// again, so that a menu does not have to wait for that.
func (s *menuLoad) startCold(users int) {
	s.t.Helper()
	s.stop()
	s.start()
	s.findBase()
	for user := range users {
		s.request(user, "GET", "session", "")
	}
	var size, cached int64
	err := filepath.WalkDir(s.site, func(path string, entry fs.DirEntry, err error) error {
		// The daemon maps the -shm files, which are small.
		if err != nil || !entry.Type().IsRegular() || strings.HasSuffix(path, "-shm") {
			return err
		}
		bytes, after, err := dropFileCache(path)
		if errors.Is(err, fs.ErrNotExist) { // The daemon has deleted it.
			return nil
		}
		size, cached = size+bytes, cached+after
		return err
	})
	if err != nil {
		s.t.Fatal(err)
	}
	if cached > size/1000 {
		s.t.Fatalf("%d of %d bytes are still in the file cache", cached, size)
	}
}

// loadAverage is the load of the machine over the last minute.
func loadAverage(t *testing.T) string {
	t.Helper()
	output, err := exec.Command("uptime").Output()
	if err != nil {
		t.Fatal(err)
	}
	_, loads, _ := strings.Cut(string(output), "load average")
	_, loads, _ = strings.Cut(loads, ": ")
	first, _, _ := strings.Cut(strings.TrimSpace(loads), " ")
	return strings.TrimSuffix(first, ",")
}

// menuLoadArticle is an article of the load. Its text is made when it is sent.
type menuLoadArticle struct {
	id, newsgroups string
	// parent is the index of the article it answers, or -1.
	parent int
}

// menuLoadArticles returns the articles of the load in the order of their
// arrival, the same in every run. The group gets size articles. With each
// come others of another group. At the beginning and at the end are those of
// a group in which each of the later articles answers one of the first.
func menuLoadArticles(size, others, replies int) []menuLoadArticle {
	random := rand.New(rand.NewPCG(3, 3))
	var articles []menuLoadArticle
	add := func(newsgroups string, parent int) {
		articles = append(articles, menuLoadArticle{
			fmt.Sprintf("<%016x.%08x@news%d.example.net>", random.Uint64(), random.Uint32(), random.IntN(97)), newsgroups, parent,
		})
	}
	for range replies {
		add(menuLoadReplies, -1)
	}
	// answered returns the index of an earlier article of the group whose
	// articles are at indexes, about 300 back on average, or -1 for one
	// article in seven, which starts a thread.
	answered := func(indexes []int) int {
		back := 1 + int(random.ExpFloat64()*300)
		if back > len(indexes) || random.IntN(7) == 0 {
			return -1
		}
		return indexes[len(indexes)-back]
	}
	var group, other []int
	for range size {
		newsgroups := menuLoadGroup
		if random.IntN(20) == 0 {
			newsgroups += "," + menuLoadOther
		}
		parent := answered(group)
		group = append(group, len(articles))
		add(newsgroups, parent)
		for range others {
			parent := answered(other)
			other = append(other, len(articles))
			add(menuLoadOther, parent)
		}
	}
	for i := range replies {
		add(menuLoadReplies, i)
	}
	return articles
}

var menuLoadSubjects = []string{"Grüße aus dem Garten, Frage zu Tomaten", "Re-reading the old manuals", "Which terminal do you use now?",
	"Änderungen am Fahrplan im nächsten Jahr", "Boot loader does not find the second disk", "Café in der Nähe gesucht",
	"Looking for a replacement power supply, 12 V", "What did you read this week?"}

// text returns the article at index i of articles, with the header of one
// that a newsreader posted and some sites relayed. Two subjects in eight
// threads are encoded, and a body has about 1,200 characters in the middle
// of the range and up to 60,000.
func (a menuLoadArticle) text(articles []menuLoadArticle, i int, now time.Time) string {
	random := rand.New(rand.NewPCG(4, uint64(i)))
	// References as newsreaders trim them: the first, and the last twenty.
	var references []string
	root := i
	for p := a.parent; p >= 0; p = articles[p].parent {
		references, root = append(references, articles[p].id), p
	}
	slices.Reverse(references)
	if len(references) > 21 {
		references = slices.Delete(references, 1, len(references)-20)
	}
	subject := fmt.Sprintf("%s (%d)", menuLoadSubjects[root%len(menuLoadSubjects)], root)
	subject = mime.QEncoding.Encode("utf-8", subject)
	if a.parent >= 0 {
		subject = "Re: " + subject
	}
	// An encoded word that is too long has become several, one for a line.
	subject = strings.ReplaceAll(subject, "?= =?", "?=\r\n =?")
	author := random.IntN(400)
	from := fmt.Sprintf("Reader %d <reader%d@example.net>", author, author)
	if author%5 == 0 {
		from = mime.BEncoding.Encode("utf-8", fmt.Sprintf("Jürgen Müller %d", author)) + fmt.Sprintf(" <juergen%d@example.net>", author)
	}
	date := now.Add(-time.Duration(len(articles)-i) * (30 * 24 * time.Hour) / time.Duration(len(articles)))
	trace := base64.StdEncoding.EncodeToString(fmt.Appendf(nil, "%064d", random.Uint64()))

	var text strings.Builder
	text.WriteString("Path: feeder.example.net!news.example.org!peer2.example.com!usenet.example.edu!reader.example.net!.POSTED.203.0.113.7!not-for-mail\r\n" +
		"From: " + from + "\r\nNewsgroups: " + a.newsgroups + "\r\nSubject: " + subject + "\r\nDate: " + date.Format(time.RFC1123Z) +
		"\r\nOrganization: A site that carries text groups\r\nMessage-ID: " + a.id + "\r\n")
	if len(references) > 0 {
		text.WriteString("References: " + strings.Join(references, "\r\n ") + "\r\n")
	}
	text.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8; format=flowed\r\nContent-Transfer-Encoding: 8bit\r\n" +
		"Injection-Date: " + date.Format(time.RFC1123Z) + "\r\nInjection-Info: reader.example.net; posting-host=\"203.0.113.7\";\r\n" +
		"\tlogging-data=\"" + trace + "\"; mail-complaints-to=\"abuse@example.net\"\r\n" +
		"User-Agent: Example Newsreader/115.0\r\nCancel-Lock: sha256:" + trace[:44] + "\r\nContent-Language: en-GB\r\n\r\n")
	length := min(int(1200*math.Exp(0.9*random.NormFloat64())), 60000)
	for end := text.Len() + length; text.Len() < end; {
		text.WriteString("> Some lines quote what somebody else wrote before, and are as long.\r\n" +
			"This is an answer, with an umlaut in it: für. Most lines are this long.\r\n\r\n")
	}
	return text.String()
}

// The load is the one that the measurement describes.
func TestMenuLoadArticles(t *testing.T) {
	t.Parallel()
	const size, others, replies = 4000, 2, 50
	articles := menuLoadArticles(size, others, replies)
	if len(articles) != size*(1+others)+2*replies {
		t.Fatalf("%d articles", len(articles))
	}
	var group, answers, encoded, bytes int
	for i, a := range articles {
		if a.parent >= i {
			t.Fatalf("article %d answers %d, which comes later", i, a.parent)
		}
		if i >= len(articles)-replies && a.parent != i-(len(articles)-replies) {
			t.Fatalf("reply %d answers %d", i, a.parent)
		}
		if strings.Split(a.newsgroups, ",")[0] != menuLoadGroup {
			continue
		}
		text := a.text(articles, i, time.Now())
		group++
		bytes += len(text)
		if strings.Contains(text, "\r\nReferences: ") {
			answers++
		}
		if strings.Contains(text, "\r\nSubject: =?") || strings.Contains(text, "\r\nSubject: Re: =?") {
			encoded++
		}
	}
	if group != size || answers < size*3/4 || answers > size*9/10 {
		t.Errorf("%d articles in the group, want %d; %d answer others", group, size, answers)
	}
	if encoded < size/5 || encoded > size/2 {
		t.Errorf("%d of %d subjects are encoded", encoded, size)
	}
	if mean := bytes / size; mean < 2000 || mean > 4500 {
		t.Errorf("an article has %d bytes on average", mean)
	}
}
