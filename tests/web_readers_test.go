package tests

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// webLoad says who uses the web newsreader beside a load of articles. The
// zero value is nobody.
type webLoad struct {
	// readers behave like people in a hurry (webPerson.read).
	readers int
	// greedy users each keep atOnce requests for a large menu running. They
	// ask again at once, also after a refusal.
	greedy, atOnce int
	// threads makes the articles of the load answer each other. Otherwise
	// they all have one subject, and a menu shows them as one thread.
	threads bool
}

// webLoadSettings reads GONN_LOAD_READERS, GONN_LOAD_GREEDY and
// GONN_LOAD_AT_ONCE. Without them nobody uses the web newsreader.
func webLoadSettings(t *testing.T) webLoad {
	t.Helper()
	load := webLoad{
		readers: loadSetting(t, "GONN_LOAD_READERS", 0),
		greedy:  loadSetting(t, "GONN_LOAD_GREEDY", 0),
		atOnce:  loadSetting(t, "GONN_LOAD_AT_ONCE", 100),
	}
	load.threads = load.readers+load.greedy > 0
	return load
}

// loadThreads puts the articles of a load into threads, the same in every
// run.
type loadThreads struct {
	random *rand.Rand
	groups map[string][]threadedArticle
}

type threadedArticle struct{ id, root, subject string }

// add makes six articles in seven an answer to one of the last hundred of
// their group, with its subject. raw is an article of ihaveArticle.
func (l *loadThreads) add(a loadArticle, raw string) string {
	if l.random == nil {
		l.random, l.groups = rand.New(rand.NewPCG(6, 6)), make(map[string][]threadedArticle)
	}
	before := l.groups[a.group]
	this := threadedArticle{a.id, a.id, "Question " + strconv.Itoa(len(before))}
	header := "Subject: " + this.subject + "\r\n"
	if len(before) > 0 && l.random.IntN(7) > 0 {
		parent := before[len(before)-1-l.random.IntN(min(len(before), 100))]
		this.root, this.subject = parent.root, parent.subject
		header = "Subject: Re: " + this.subject + "\r\nReferences: " + parent.root
		if parent.id != parent.root {
			header += " " + parent.id
		}
		header += "\r\n"
	}
	l.groups[a.group] = append(before, this)
	return strings.Replace(raw, "Subject: Fixture\r\n", header, 1)
}

// What a person in a hurry does. With these he makes about one request a
// second, and is done with a group after about 15 seconds.
const (
	webPersonGroups   = 20 // subscribed groups, or all if there are fewer
	webPersonArticles = 5  // articles read in a visit to a group
	webPersonPosts    = 5  // one visit in so many ends with an answer
	webPersonTries    = 3  // attempts at a request that is refused
)

// webReaders are the users of the web newsreader beside a load. Each has an
// account, a session and a connection of his own.
type webReaders struct {
	t            *testing.T
	load         webLoad
	binary, site string
	base         string
	people       []*webPerson

	// greed ends the requests of the greedy users, and quit the visits of
	// the others, whose last requests are waited for.
	greed    context.Context
	endGreed context.CancelFunc
	quit     chan struct{}
	running  sync.WaitGroup

	mu    sync.Mutex
	calls webCalls
}

// webCalls are the requests by kind. Those of greedy users have a name of
// their own.
type webCalls map[string]*webCallTimes

const greedyMenu = "greedy menu"

// webCallTimes are the requests of one kind, with their times from sending
// to the last byte of the answer.
type webCallTimes struct {
	answered, refused []time.Duration
	// statuses counts the refusals and errors, and unanswered what ended
	// without an answer.
	statuses   map[int]int
	unanswered int
	firstError string
	// listed counts the articles in menus, and largest those in the
	// largest one.
	listed, largest int
}

type webPerson struct {
	w      *webReaders
	random *rand.Rand
	client *http.Client
	cookie string
	greedy bool
}

// newWebReaders makes the accounts on a running daemon, which already has
// the groups of the load, and logs them in. Without any it changes nothing.
func newWebReaders(t *testing.T, binary, site string, load webLoad) *webReaders {
	t.Helper()
	w := &webReaders{t: t, load: load, binary: binary, site: site, quit: make(chan struct{}), calls: make(webCalls)}
	w.greed, w.endGreed = context.WithCancel(t.Context())
	t.Cleanup(w.endGreed)
	users := load.readers + load.greedy
	if users == 0 {
		return w
	}
	for _, setting := range [][2]string{{"path-identity", "load.example.net"}, {"web.address", "127.0.0.1:0"}, {"web.readers", "true"}, {"web.enabled", "true"}} {
		controlTestCommand(t, binary, site, true, "config", "set", setting[0], setting[1])
	}
	w.base = "https://" + transitTestAddress(t, controlTestCommand(t, binary, site, true, "stats"), "management HTTPS") + "/readers/api/v1/"
	password := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(password, []byte("fixture-reader\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for i := range users {
		p := &webPerson{w: w, random: rand.New(rand.NewPCG(5, uint64(i))), greedy: i >= load.readers}
		transport := &http.Transport{TLSClientConfig: transitTestCertificate(t, site), ForceAttemptHTTP2: true}
		t.Cleanup(transport.CloseIdleConnections)
		p.client = &http.Client{Transport: transport, Timeout: 2 * time.Minute}
		name := fmt.Sprintf("person%d", i)
		controlTestCommand(t, binary, site, true, "reader", "add", name, "--groups", "local.*", "--password-file", password)
		p.prepare("POST", "session", `{"username":"`+name+`","password":"fixture-reader"}`)
		p.prepare("PUT", "settings", `{"post-identity":{"name":"`+name+`","address":"`+name+`@example.net"}}`)
		var present struct{ Version string }
		if err := json.Unmarshal(p.prepare("GET", "groups", ""), &present); err != nil {
			t.Fatal(err)
		}
		groups, _ := json.Marshal(p.subscriptions(loadSetting(t, "GONN_LOAD_GROUPS", 0)))
		p.prepare("PUT", "subscriptions", `{"version":"`+present.Version+`","groups":`+string(groups)+`}`)
		w.people = append(w.people, p)
	}
	return w
}

// subscriptions chooses among the groups of addLoadGroups, busy and quiet
// ones alike.
func (p *webPerson) subscriptions(groups int) []string {
	if groups == 0 {
		return []string{"local.carried"}
	}
	var names []string
	for _, i := range p.random.Perm(groups)[:min(groups, webPersonGroups)] {
		names = append(names, loadGroup(i))
	}
	return names
}

// start lets everybody begin. The readers do so within two seconds.
func (w *webReaders) start() {
	for _, p := range w.people {
		if !p.greedy {
			w.running.Go(p.read)
			continue
		}
		for range w.load.atOnce {
			w.running.Go(p.grab)
		}
	}
}

// stop ends all visits, and reports and returns the requests.
func (w *webReaders) stop() webCalls {
	w.t.Helper()
	if len(w.people) == 0 {
		return nil
	}
	w.endGreed()
	close(w.quit)
	w.running.Wait()
	w.t.Logf("%d readers and %d greedy users with %d requests at once each:\n%s",
		w.load.readers, w.load.greedy, w.load.atOnce, w.calls.table())
	for line := range strings.SplitSeq(controlTestCommand(w.t, w.binary, w.site, true, "stats"), "\n") {
		if strings.HasPrefix(line, "web reader") {
			w.t.Log(line)
		}
	}
	for name, c := range w.calls {
		if len(c.answered) == 0 && w.load.greedy == 0 {
			w.t.Errorf("no %q was answered", name)
		}
		for status, count := range c.statuses {
			switch status {
			case http.StatusTooManyRequests, http.StatusServiceUnavailable:
			case http.StatusNotFound: // The buffer wrapped since the menu.
				w.t.Logf("%d times %q found no article", count, name)
			default:
				w.t.Errorf("%d times %q got status %d: %s", count, name, status, c.firstError)
			}
		}
	}
	return w.calls
}

// read visits one group after the other until the load ends: the list of
// groups, the menu of one with unread articles, a few of them chosen and
// read, each marked read when it is done, now and then an answer, and all
// the rest marked read.
func (p *webPerson) read() {
	if !p.pause(0, 2*time.Second) {
		return
	}
	for p.visit() {
	}
}

// visit returns false when the load has ended.
func (p *webPerson) visit() bool {
	var list struct {
		Groups []struct {
			Name   string
			Unread int
		}
	}
	if !p.ask("groups", "GET", "groups", "", &list) {
		return p.pause(time.Second, 3*time.Second)
	}
	list.Groups = slices.DeleteFunc(list.Groups, func(g struct {
		Name   string
		Unread int
	}) bool {
		return g.Unread == 0
	})
	if len(list.Groups) == 0 {
		return p.pause(time.Second, 3*time.Second)
	}
	if !p.pause(500*time.Millisecond, 1500*time.Millisecond) {
		return false
	}

	group := list.Groups[p.random.IntN(len(list.Groups))].Name
	var menu struct {
		Through int64
		Threads []struct {
			Articles []struct{ Number int64 }
		}
	}
	if !p.ask("menu", "GET", "groups/"+group+"/menu", "", &menu) {
		return p.pause(time.Second, 3*time.Second)
	}
	if !p.pause(time.Second, 3*time.Second) {
		return false
	}
	listed := 0
	for _, thread := range menu.Threads {
		listed += len(thread.Articles)
	}
	p.w.listed(listed)
	chosen := make(map[int64]bool)
	for range min(webPersonArticles, len(menu.Threads)) {
		thread := menu.Threads[p.random.IntN(len(menu.Threads))]
		chosen[thread.Articles[p.random.IntN(len(thread.Articles))].Number] = true
	}
	numbers := slices.Sorted(maps.Keys(chosen))
	if len(numbers) > 0 {
		selected, _ := json.Marshal(numbers)
		p.ask("marks", "POST", "marks", `{"group":"`+group+`","selected":`+string(selected)+`}`, nil)
	}
	var article struct{ MessageID string }
	for _, number := range numbers {
		p.ask("article", "GET", fmt.Sprintf("groups/%s/articles/%d", group, number), "", &article)
		if !p.pause(time.Second, 3*time.Second) {
			return false
		}
		p.ask("marks", "POST", "marks", fmt.Sprintf(`{"group":"%s","read":[%d]}`, group, number), nil)
	}
	if article.MessageID != "" && p.random.IntN(webPersonPosts) == 0 {
		if !p.pause(2*time.Second, 4*time.Second) {
			return false
		}
		post, _ := json.Marshal(map[string]any{
			"key": fmt.Sprintf("%016x%016x", p.random.Uint64(), p.random.Uint64()), "answers": article.MessageID,
			"groups": []string{group}, "subject": "Re: Fixture", "text": "> xxx\nAn answer in a hurry.",
		})
		p.ask("post", "POST", "articles", string(post), nil)
	}
	p.ask("finish a group", "POST", "marks", fmt.Sprintf(`{"group":"%s","read":[[1,%d]]}`, group, max(menu.Through, 1)), nil)
	return p.pause(500*time.Millisecond, 1500*time.Millisecond)
}

// posted is the number of posts that gonn has accepted so far.
func (w *webReaders) posted() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	if c := w.calls["post"]; c != nil {
		return len(c.answered)
	}
	return 0
}

// listed counts the articles of a reader's menu.
func (w *webReaders) listed(articles int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	c := w.calls.of("menu")
	c.listed, c.largest = c.listed+articles, max(c.largest, articles)
}

// grab is one of the requests that a greedy user keeps running: for a menu
// of the newest articles of the busiest group, which he never marks read.
func (p *webPerson) grab() {
	group := "local.carried"
	if loadSetting(p.w.t, "GONN_LOAD_GROUPS", 0) > 0 {
		group = loadGroup(0)
	}
	for p.w.greed.Err() == nil {
		p.once(p.w.greed, greedyMenu, "GET", "groups/"+group+"/menu", "")
	}
}

// pause waits for a random time between two, and returns false when the load
// has ended.
func (p *webPerson) pause(from, to time.Duration) bool {
	select {
	case <-p.w.quit:
		return false
	case <-time.After(from + p.random.N(to-from)):
		return true
	}
}

// ask sends a request as the app should: after a refusal it waits as long as
// gonn says and tries again. It decodes the answer into value, and returns
// false without one.
func (p *webPerson) ask(name, method, path, body string, value any) bool {
	for range webPersonTries {
		status, answer, wait := p.once(p.w.t.Context(), name, method, path, body)
		if status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable {
			if !p.pause(wait, wait+wait/2) {
				return false
			}
			continue
		}
		if status != http.StatusOK || value == nil {
			return status == http.StatusOK
		}
		if err := json.Unmarshal(answer, value); err != nil {
			p.w.t.Errorf("the answer to %q is not valid: %v", name, err)
			return false
		}
		return true
	}
	return false
}

// once sends one request and counts it. The status is zero without an answer.
func (p *webPerson) once(ctx context.Context, name, method, path, body string) (status int, answer []byte, wait time.Duration) {
	began := time.Now()
	resp, answer, err := p.send(ctx, method, path, body)
	took := time.Since(began)
	if err != nil && ctx.Err() != nil {
		return 0, nil, 0 // The load has ended.
	}
	w := p.w
	w.mu.Lock()
	defer w.mu.Unlock()
	c := w.calls.of(name)
	switch {
	case err != nil:
		c.unanswered++
		if c.unanswered == 1 {
			w.t.Logf("%q without an answer: %v", name, err)
		}
		return 0, nil, 0
	case resp.StatusCode < 300:
		c.answered = append(c.answered, took)
	default:
		c.refused = append(c.refused, took)
		c.statuses[resp.StatusCode]++
		c.firstError = cmp.Or(c.firstError, fmt.Sprintf("%.200s", answer))
	}
	seconds, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
	return resp.StatusCode, answer, max(time.Duration(seconds)*time.Second, time.Second)
}

func (p *webPerson) send(ctx context.Context, method, path, body string) (*http.Response, []byte, error) {
	r, err := http.NewRequestWithContext(ctx, method, p.w.base+path, strings.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	if p.cookie != "" {
		r.Header.Set("Cookie", p.cookie)
	}
	resp, err := p.client.Do(r)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(resp.Body)
	return resp, answer, err
}

// prepare sends a request before the load, which must succeed.
func (p *webPerson) prepare(method, path, body string) []byte {
	p.w.t.Helper()
	resp, answer, err := p.send(p.w.t.Context(), method, path, body)
	if err != nil || resp.StatusCode >= 300 {
		p.w.t.Fatalf("%s %s: %s, %v", method, path, answer, err)
	}
	for _, set := range resp.Cookies() {
		p.cookie = set.Name + "=" + set.Value
	}
	return answer
}

func (c *webCallTimes) add(more *webCallTimes) {
	c.answered = append(c.answered, more.answered...)
	c.refused = append(c.refused, more.refused...)
	c.unanswered += more.unanswered
	c.listed, c.largest = c.listed+more.listed, max(c.largest, more.largest)
	for status, count := range more.statuses {
		c.statuses[status] += count
	}
}

// of returns the requests of one kind, to add to.
func (c webCalls) of(name string) *webCallTimes {
	if c[name] == nil {
		c[name] = &webCallTimes{statuses: make(map[int]int)}
	}
	return c[name]
}

// table shows the requests of each kind, and of all readers together.
func (c webCalls) table() string {
	var out strings.Builder
	out.WriteString("| Request | Answered | Median | 99 % | Slowest | 429 | 503 | Refusal: median | 99 % | Slowest | No answer |\n|---|---|---|---|---|---|---|---|---|---|---|\n")
	readers := webCalls{}.of("")
	for _, name := range slices.Sorted(maps.Keys(c)) {
		out.WriteString(c[name].line(name))
		if name != greedyMenu {
			readers.add(c[name])
		}
	}
	out.WriteString(readers.line("all of the readers"))
	if menus := len(c.of("menu").answered); menus > 0 {
		fmt.Fprintf(&out, "The readers' menus had %d articles on average and at most %d.\n", readers.listed/menus, readers.largest)
	}
	return out.String()
}

func (c *webCallTimes) line(name string) string {
	return fmt.Sprintf("| %s | %d | %s | %d | %d | %s | %d |\n", name, len(c.answered), timesOf(c.answered),
		c.statuses[http.StatusTooManyRequests], c.statuses[http.StatusServiceUnavailable], timesOf(c.refused), c.unanswered)
}

// timesOf gives the median, the 99th percentile and the maximum as cells of
// a table.
func timesOf(times []time.Duration) string {
	if len(times) == 0 {
		return "– | – | –"
	}
	slices.Sort(times)
	cell := func(i int) string { return fmt.Sprintf("%.1f ms", float64(times[i].Microseconds())/1000) }
	return cell(len(times)/2) + " | " + cell(len(times)*99/100) + " | " + cell(len(times)-1)
}

// processUse is what a process has used.
type processUse struct {
	// cpu is its time on the CPUs, and memory the largest resident memory
	// seen, in bytes, with the pages of files it maps.
	cpu    time.Duration
	memory int64
}

// watchProcess looks at a process twice a second until stop is called.
func watchProcess(t *testing.T, pid int) (stop func() processUse) {
	t.Helper()
	var use processUse
	look := func() error {
		output, err := exec.Command("ps", "-o", "rss=,time=", "-p", strconv.Itoa(pid)).Output()
		if err != nil {
			return fmt.Errorf("ps: %w", err)
		}
		fields := strings.Fields(string(output))
		if len(fields) != 2 {
			return fmt.Errorf("ps says %q", output)
		}
		kib, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil {
			return err
		}
		use.memory = max(use.memory, kib<<10)
		use.cpu, err = parseProcessTime(fields[1])
		return err
	}
	if err := look(); err != nil {
		t.Fatal(err)
	}
	before := use.cpu
	quit, done := make(chan struct{}), make(chan error, 1)
	go func() {
		for {
			select {
			case <-quit:
				done <- look()
				return
			case <-time.After(500 * time.Millisecond):
				_ = look()
			}
		}
	}()
	return func() processUse {
		close(quit)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		use.cpu -= before
		return use
	}
}

// parseProcessTime reads the CPU time of ps: [[days-]hours:]minutes:seconds,
// on macOS with hundredths and any number of minutes.
func parseProcessTime(text string) (time.Duration, error) {
	days, clock, found := strings.Cut(text, "-")
	if !found {
		days, clock = "0", text
	}
	total, err := strconv.ParseFloat(days, 64)
	if err != nil {
		return 0, err
	}
	parts := strings.Split(clock, ":")
	if len(parts) < 3 {
		parts = append([]string{"0"}, parts...)
	}
	for i, part := range parts {
		n, err := strconv.ParseFloat(part, 64)
		if err != nil {
			return 0, err
		}
		total = total*[]float64{24, 60, 60}[i] + n
	}
	return time.Duration(total * float64(time.Second)), nil
}

// The articles of a load answer earlier ones of their group.
func TestLoadThreads(t *testing.T) {
	t.Parallel()
	const n, groups = 7000, 10
	var threads loadThreads
	earlier, answers := map[string]string{}, 0
	for _, a := range loadArticles(n, groups, true) {
		raw := threads.add(a, ihaveArticle(a.id, a.group, time.Now(), "", "x\r\n"))
		header, _, _ := strings.Cut(raw, "\r\n\r\n")
		_, references, found := strings.Cut(header, "\r\nReferences: ")
		if reply := strings.Contains(header, "\r\nSubject: Re: Question "); reply != found {
			t.Fatalf("a reply has References, and only a reply:\n%s", raw)
		}
		if found {
			answers++
			references, _, _ = strings.Cut(references, "\r\n")
			for id := range strings.FieldsSeq(references) {
				if earlier[id] != a.group {
					t.Fatalf("%s is not an earlier article of %s:\n%s", id, a.group, raw)
				}
			}
		}
		earlier[a.id] = a.group
	}
	if answers < n*8/10 || answers > n*9/10 {
		t.Errorf("%d of %d articles are answers, want six in seven", answers, n)
	}
}

func TestParseProcessTime(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]time.Duration{
		"0:01.50": 1500 * time.Millisecond, "135:02.00": 135*time.Minute + 2*time.Second,
		"01:02:03": time.Hour + 2*time.Minute + 3*time.Second, "1-00:00:01": 24*time.Hour + time.Second,
	} {
		if got, err := parseProcessTime(text); got != want || err != nil {
			t.Errorf("%s = %v, %v; want %v", text, got, err, want)
		}
	}
}

// TestReaderLoad compares the loads of TestTransitLoad and TestRelayLoad with
// and without users of the web newsreader, and shows what happens at the
// limits of the web interface. The runs take turns, and every other round
// goes backwards. It runs only when GONN_LOAD_RUNS, the number of rounds, is
// set:
//
//	GONN_LOAD_RUNS=5 GONN_LOAD_ARTICLES=400000 GONN_LOAD_GROUPS=500 go test -mod=vendor -timeout 60m -run 'TestReaderLoad$' -v ./tests
//
// GONN_LOAD_KINDS is a list of ingest, relay and limits (default all).
// GONN_LOAD_READERS is the number of readers (default 50). The other settings
// are those of TestTransitLoad, but the buffer has room for all articles.
func TestReaderLoad(t *testing.T) {
	rounds := loadSetting(t, "GONN_LOAD_RUNS", 0)
	if rounds == 0 {
		t.Skip("set GONN_LOAD_RUNS to compare loads with and without web readers")
	}
	articles := loadSetting(t, "GONN_LOAD_ARTICLES", 400000)
	if os.Getenv("GONN_LOAD_BUFFER") == "" {
		body := max(loadSetting(t, "GONN_LOAD_BODY", 2048), 2048)
		t.Setenv("GONN_LOAD_BUFFER", fmt.Sprintf("%dMiB", 64+articles/1024*(body+1024)/1024))
	}
	// The daily expiry must not fall into a run.
	t.Setenv("GONN_ARTICLES_EXPIRE_AT", time.Now().Add(12*time.Hour).Format("15:04"))
	nobody := webLoad{threads: true}
	people := webLoad{readers: loadSetting(t, "GONN_LOAD_READERS", 50), threads: true}
	one, many := people, people
	one.greedy, one.atOnce = 1, 100
	many.greedy, many.atOnce = 40, 8
	type run struct {
		name    string
		measure func(*testing.T, int, webLoad) loadResult
		beside  webLoad
		results []loadResult
	}
	var runs []*run
	for kind := range strings.FieldsSeq(cmp.Or(os.Getenv("GONN_LOAD_KINDS"), "ingest relay limits")) {
		switch kind {
		case "ingest":
			runs = append(runs, &run{"ingest, nobody reads", transitLoad, nobody, nil}, &run{"ingest, readers", transitLoad, people, nil})
		case "relay":
			runs = append(runs, &run{"relay, nobody reads", relayLoad, nobody, nil}, &run{"relay, readers", relayLoad, people, nil})
		case "limits":
			runs = append(runs, &run{"ingest, readers and 1 user with 100 at once", transitLoad, one, nil},
				&run{"ingest, readers and 40 users with 8 at once each", transitLoad, many, nil})
		default:
			t.Fatalf("GONN_LOAD_KINDS has %q; it can have ingest, relay and limits", kind)
		}
	}
	for round := range rounds {
		order := slices.Clone(runs)
		if round%2 == 1 {
			slices.Reverse(order)
		}
		for _, r := range order {
			if !t.Run(fmt.Sprintf("%d %s", round+1, r.name), func(t *testing.T) {
				if r.beside.greedy > 0 && os.Getenv("GONN_LOAD_SECONDS") == "" {
					// Greedy users can slow the feed down to very little.
					t.Setenv("GONN_LOAD_SECONDS", "30")
				}
				before := loadAverage(t)
				result := r.measure(t, articles, r.beside)
				result.loadBefore = before
				r.results = append(r.results, result)
			}) {
				t.FailNow()
			}
		}
	}
	var table strings.Builder
	table.WriteString("| Load | Articles/s, median | All runs, in order | CPU time of gonn, median | Largest memory | Load average before each run |\n|---|---|---|---|---|---|\n")
	for _, r := range runs {
		var rates, cpu []float64
		var each, loads []string
		var memory int64
		for _, result := range r.results {
			rates, cpu = append(rates, result.rate), append(cpu, result.use.cpu.Seconds())
			each, loads = append(each, fmt.Sprintf("%.0f", result.rate)), append(loads, result.loadBefore)
			memory = max(memory, result.use.memory)
		}
		fmt.Fprintf(&table, "| %s | %.0f | %s | %.0f s | %d MB | %s |\n",
			r.name, median(rates), strings.Join(each, ", "), median(cpu), memory/1e6, strings.Join(loads, ", "))
	}
	t.Logf("%d articles in each run\n%s", articles, table.String())
	for _, r := range runs {
		calls := make(webCalls)
		for _, result := range r.results {
			for name, c := range result.calls {
				calls.of(name).add(c)
			}
		}
		if len(calls) > 0 {
			t.Logf("%s, the requests of all runs together\n%s", r.name, calls.table())
		}
	}
}

func median(values []float64) float64 {
	values = slices.Sorted(slices.Values(values))
	return (values[(len(values)-1)/2] + values[len(values)/2]) / 2
}
