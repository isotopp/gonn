package tests

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"
)

// spamTryReply has what the tests read of the reply of gonn spam rule try.
type spamTryReply struct {
	Rule struct {
		Name string `json:"name"`
	} `json:"rule"`
	Articles int  `json:"articles"`
	Exempt   int  `json:"exempt"`
	Complete bool `json:"complete"`
	Found    int  `json:"found"`
	Hits     []struct {
		MessageID string   `json:"message_id"`
		Groups    []string `json:"groups"`
	} `json:"hits"`
}

// A try finds the known hits in several groups, the latest first, and nothing else.
// It leaves out dropped articles and those for moderated groups, and changes nothing.
func TestSpamRuleTry(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	t.Cleanup(startControlTestDaemon(t, binary, site))
	configureIHAVEPeer(t, binary, site)
	gonn := func(args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, site, true, args...)
	}
	try := func(args ...string) (reply spamTryReply, ids string) {
		t.Helper()
		if err := json.Unmarshal([]byte(gonn(append([]string{"spam", "rule", "try", "--output", "json"}, args...)...)), &reply); err != nil {
			t.Fatal(err)
		}
		for _, hit := range reply.Hits {
			ids += strings.Trim(hit.MessageID, "<>") + " "
		}
		return reply, strings.TrimSpace(ids)
	}
	if out := gonn("spam", "rule", "try", "--field", "body", "--pattern", "casino"); !strings.HasPrefix(out, "hits: 0; looked at 0 articles") {
		t.Errorf("an empty site: %q", out)
	}
	gonn("group", "add", "local.a")
	gonn("group", "add", "local.b")
	gonn("group", "add", "local.mod", "--moderated")
	in, reader := dialIHAVEPeer(t, binary, site)
	defer in.Close()
	send := func(id, newsgroups, header, body string) {
		t.Helper()
		offerArticle(t, in, reader, id, ihaveArticle(id, newsgroups, time.Now(), header, body), 235)
	}
	send("<a1@x>", "local.a", "", "Our casino\r\n")
	send("<a2@x>", "local.a", "", "Our garden\r\n")
	send("<b1@x>", "local.b", "", "Our CASINO\r\n")
	send("<ab@x>", "local.a,local.b", "", "A casino\r\n")
	send("<mod@x>", "local.mod", "Approved: m@x.example\r\n", "Our casino\r\n")
	gonn("spam", "rule", "add", "casino", "--field", "body", "--pattern", "casino", "--action", "drop", "--yes")
	send("<dropped@x>", "local.a", "", "Our casino\r\n")
	counts := func() string {
		t.Helper()
		return gonn("spam", "rule", "list", "--output", "json") + gonn("spam", "status", "--output", "json") + gonn("spam", "list")
	}
	before := counts()

	for _, c := range []struct {
		args     []string
		want     string
		complete bool
	}{
		{[]string{"casino"}, "ab@x b1@x a1@x", true},
		{[]string{"--field", "body", "--pattern", "casino"}, "ab@x b1@x a1@x", true},
		{[]string{"--field", "body", "--pattern", "casino", "--groups", "local.b", "--limit", "0"}, "ab@x b1@x", true},
		{[]string{"--field", "body", "--pattern", "casino", "--limit", "2"}, "ab@x b1@x", false},
		{[]string{"--field", "path", "--pattern", "^source\\.example!", "--groups", "local.b"}, "ab@x b1@x", true},
		{[]string{"--field", "subject", "--pattern", "nothing"}, "", true},
	} {
		reply, ids := try(c.args...)
		if ids != c.want || reply.Complete != c.complete || reply.Found != len(reply.Hits) {
			t.Errorf("%q: %q in %+v; want %q", c.args, ids, reply, c.want)
		}
		if c.complete && (reply.Articles != 5 || reply.Exempt != 1) {
			t.Errorf("%q looked at %d articles, %d of them exempt; want 5 and 1", c.args, reply.Articles, reply.Exempt)
		}
	}
	if reply, _ := try("casino"); reply.Rule.Name != "casino" || fmt.Sprint(reply.Hits[0].Groups) != "[local.a local.b]" {
		t.Errorf("the rule and the groups: %+v", reply)
	}
	out := gonn("spam", "rule", "try", "casino", "--limit", "1")
	if !regexp.MustCompile(`^TIME +SENDER +SUBJECT +GROUPS +MESSAGE-ID\n[-0-9]{10} [:0-9]{8}  Poster <poster@example.net> +Fixture +local.a,local.b +<ab@x>\n` +
		`hits: 1; looked at 2 articles that arrived since .*\n1 of them cannot be hit, .*\nstopped there; the try was to go back to .*\n$`).MatchString(out) {
		t.Errorf("the text form:\n%s", out)
	}
	if after := counts(); after != before {
		t.Errorf("the tries changed\n%s\nto\n%s", before, after)
	}

	for want, args := range map[string][]string{
		`there is no rule "other"`:           {"other"},
		"name a rule, or describe one":       {"--field", "body"},
		"but not both":                       {"casino", "--field", "body"},
		"--days must be 1 to 3650":           {"casino", "--days", "0"},
		"--limit must be 0 or more":          {"casino", "--limit", "-1"},
		"the field must be from, subject":    {"--field", "other", "--pattern", "x"},
		"the groups must be a group pattern": {"--field", "body", "--pattern", "x", "--groups", "a["},
	} {
		if out := controlTestCommand(t, binary, site, false, append([]string{"spam", "rule", "try"}, args...)...); !strings.Contains(out, want) {
			t.Errorf("try %q: %s", args, out)
		}
	}
}

// startTries keeps one try of a rule after the other running, until stop. stop
// returns how many articles they looked at.
func startTries(t *testing.T, binary, site string) (stop func() int) {
	t.Helper()
	ending, ended := make(chan struct{}), make(chan int, 1)
	go func() {
		looked := 0
		for {
			select {
			case <-ending:
				ended <- looked
				return
			default:
			}
			// Nothing has the text, so each try goes to the end.
			output, err := exec.Command(binary, "--site", site, "spam", "rule", "try", "--field", "body", "--pattern", "casino|roulette", "--output", "json").Output()
			var reply spamTryReply
			if err == nil {
				err = json.Unmarshal(output, &reply)
			}
			if err != nil {
				t.Errorf("a try beside the load: %v", err)
				ended <- looked
				return
			}
			looked += reply.Articles
		}
	}()
	return func() int { close(ending); return <-ended }
}
