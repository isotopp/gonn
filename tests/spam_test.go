package tests

import (
	"strings"
	"testing"
	"time"
)

// The modes of the spam filter and the setting of a peer take effect without a
// restart, and gonn stats counts what is dropped.
func TestSpamFilterIsSetLive(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	t.Cleanup(startControlTestDaemon(t, binary, site))
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "group", "add", "local.carried")
	in, reader := dialIHAVEPeer(t, binary, site)
	defer in.Close()
	expect := func(name, accepted, dropped string) {
		t.Helper()
		id := "<" + name + "@example.net>"
		offerArticle(t, in, reader, id, ihaveArticle(id, "local.carried,alt.a,alt.b", time.Now(), "", "fixture\r\n"), 235)
		if stats := controlTestCommand(t, binary, site, true, "stats"); !strings.Contains(stats, "articles accepted: "+accepted+"\n") ||
			!strings.Contains(stats, "articles spam: "+dropped+"\n") {
			t.Errorf("%s: want %s accepted and %s dropped:\n%s", name, accepted, dropped, stats)
		}
	}

	controlTestCommand(t, binary, site, true, "config", "set", "spam.crosspost-limit", "2")
	expect("reported", "1", "0")
	controlTestCommand(t, binary, site, true, "spam", "mode", "crosspost", "drop")
	expect("dropped", "1", "1")
	if out := controlTestCommand(t, binary, site, true, "spam", "status"); out != `CHECK      MODE    LIMITS
crosspost  drop    spam.crosspost-limit 2
binary     report  none
body       report  spam.body-limit 5, spam.body-followup-limit 10
sender     report  spam.sender-limit 20
host       report  spam.host-limit 20
moderated groups: exempt
groups that take binaries: those with binaries as a part of their name
` {
		t.Errorf("status:\n%s", out)
	}
	controlTestCommand(t, binary, site, true, "peer", "spam", "upstream", "report")
	expect("only-reported", "2", "1")
	controlTestCommand(t, binary, site, true, "peer", "spam", "upstream", "check")
	expect("dropped-again", "2", "2")

	for _, bad := range [][]string{{"crosspost", "on"}, {"other", "drop"}} {
		if out := controlTestCommand(t, binary, site, false, "spam", "mode", bad[0], bad[1]); !strings.Contains(out, "report or drop") && !strings.Contains(out, "the checks are crosspost, binary") {
			t.Errorf("spam mode %q: %s", bad, out)
		}
	}
}
