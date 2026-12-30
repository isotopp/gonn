package tests

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// A rule goes from its command to its first hits, which survive a restart. A file
// that was changed by hand is not overwritten, and a broken one changes nothing.
func TestSpamRules(t *testing.T) {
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
	refused := func(want string, args ...string) {
		t.Helper()
		if out := controlTestCommand(t, binary, site, false, args...); !strings.Contains(out, want) {
			t.Errorf("gonn %q: %s; want %q", args, out, want)
		}
	}
	gonn("group", "add", "local.carried")
	in, reader := dialIHAVEPeer(t, binary, site)
	defer in.Close()
	expect := func(name, body, accepted, dropped string) {
		t.Helper()
		id := "<" + name + "@example.net>"
		offerArticle(t, in, reader, id, ihaveArticle(id, "local.carried", time.Now(), "", body+"\r\n"), 235)
		if stats := gonn("stats"); !strings.Contains(stats, "articles accepted: "+accepted+"\n") || !strings.Contains(stats, "articles spam: "+dropped+"\n") {
			t.Errorf("%s: want %s accepted and %s dropped:\n%s", name, accepted, dropped, stats)
		}
	}

	if out := gonn("spam", "rule", "list"); out != "there are no rules\n" {
		t.Errorf("list: %q", out)
	}
	if out := gonn("spam", "rule", "add", "casino", "--field", "body", "--pattern", "casino|roulette", "--comment", "the casino people"); out != "added rule casino: report\n" {
		t.Errorf("add: %q", out)
	}
	expect("reported", "Our CASINO", "1", "0")
	if out := gonn("spam", "rule", "set", "casino", "--action", "drop", "--yes"); out != "made buffer spam of 64 MiB\nchanged rule casino: drop\n" {
		t.Errorf("set: %q", out)
	}
	expect("dropped", "Our casino", "1", "1")
	if out := gonn("spam", "rule", "add", "ours", "--field", "body", "--pattern", "our own", "--action", "accept", "--until", "2099-12-31", "--groups", "local.*"); out != "added rule ours: accept\n" {
		t.Errorf("add: %q", out)
	}
	expect("accepted", "Our own casino", "2", "1")
	refused("already", "spam", "rule", "add", "casino", "--field", "body", "--pattern", "x")
	refused(`no rule "other"`, "spam", "rule", "set", "other", "--action", "drop")
	refused("nothing to change", "spam", "rule", "set", "casino")
	refused(`rule "casino": the pattern is not a regular expression`, "spam", "rule", "set", "casino", "--pattern", "a(b")
	if out := gonn("spam", "rule", "add", "digits", "--field", "body", "--pattern", `\d{30}`, "--until", "2020-01-31"); !strings.Contains(out, "has passed") || !strings.Contains(out, "tries it on every article") {
		t.Errorf("add an old and slow rule: %q", out)
	}
	list := func() string {
		return regexp.MustCompile(`\d{4}-\d\d-\d\d \d\d:\d\d`).ReplaceAllString(gonn("spam", "rule", "list"), "0000-00-00 00:00")
	}
	want := `NAME    ACTION  HITS  LAST HIT          UNTIL              GROUPS   FIELD  PATTERN          COMMENT
casino  drop    2     0000-00-00 00:00  -                  -        body   casino|roulette  the casino people
ours    accept  1     0000-00-00 00:00  2099-12-31         local.*  body   our own
digits  report  0     never             2020-01-31 (over)  -        body   \d{30}
`
	if out := list(); out != want {
		t.Errorf("list:\n%s\nwant\n%s", out, want)
	}

	path := filepath.Join(site, "spam-rules.yaml")
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	edited := strings.Replace(string(saved), "casino|roulette", "casino|roulette|poker # by hand", 1)
	broken := strings.Replace(edited, `'\d{30}'`, "a(b", 1)
	if broken == edited {
		broken = strings.Replace(edited, `\d{30}`, "a(b", 1)
	}
	write(broken)
	refused(`rule "digits": the pattern is not a regular expression: missing closing )`, "reload")
	refused("spam-rules.yaml", "spam", "rule", "remove", "digits")
	expect("still-dropped", "Our casino", "2", "2")
	write(edited)
	refused("has changes that are not loaded yet; run gonn reload", "spam", "rule", "remove", "digits")
	gonn("reload")
	expect("poker", "poker", "2", "3")
	if out := gonn("spam", "rule", "remove", "digits", "ours"); out != "removed rule digits\nremoved rule ours\n" {
		t.Errorf("remove: %q", out)
	}
	if now, _ := os.ReadFile(path); !strings.Contains(string(now), "poker # by hand") || strings.Contains(string(now), "digits") {
		t.Errorf("the file:\n%s", now)
	}

	stop()
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	write(broken)
	if out, err := exec.Command(binary, "--site", site, "serve").CombinedOutput(); err == nil || !strings.Contains(string(out), `spam-rules.yaml: rule "digits": the pattern`) {
		t.Errorf("a start with a broken file: %v\n%s", err, out)
	}
	write(string(good))
	stop = sync.OnceFunc(startControlTestDaemon(t, binary, site))
	var reply struct {
		Rules []struct {
			Name    string     `json:"name"`
			Hits    int        `json:"hits"`
			LastHit *time.Time `json:"last_hit"`
		} `json:"rules"`
	}
	if err := json.Unmarshal([]byte(gonn("spam", "rule", "list", "--output", "json")), &reply); err != nil {
		t.Fatal(err)
	}
	if len(reply.Rules) != 1 || reply.Rules[0].Hits != 1 || reply.Rules[0].LastHit == nil {
		t.Errorf("after the restart: %+v", reply)
	}
}
