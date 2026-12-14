//go:build conformance

package conformance

import (
	"fmt"
	"strings"
	"testing"
)

// The Path update on acceptance (RFC 5537 sections 3.2.1 and 3.6 step 7;
// T-10): an article from INN is stored and served at gonn with
// "gonn-conformance.test!!server.home.koehntopp.de!" in front, since the
// leftmost identity is that of the sending peer. An article from gonn
// reaches INN with gonn's identity once, after INN's own.
func TestPathOnRelay(t *testing.T) {
	setup := requireSetup(t)
	t.Parallel()

	fromINN, article := testArticle("local.two", "path-i2g")
	if response := post(t, setup.INNReader(t), article); response.Code != 240 {
		t.Fatalf("POST to INN: %s", response)
	}
	fromGonn, article := testArticle("local.one", "path-g2i")
	if response := takeThis(t, setup.GonnTransit(t), fromGonn, article); response.Code != 239 {
		t.Fatalf("TAKETHIS to gonn: %s", response)
	}

	if response := waitStat(t, setup.GonnReader, fromINN, 223, relayWait); response.Code != 223 {
		t.Fatalf("INN's article at gonn: %s", response)
	}
	path := headerOf(t, setup.GonnReader(t), fromINN, "Path")
	want := gonnSite.Identity + "!!" + innSite.Identity + "!"
	check(t, "path: an article from INN is served at gonn with gonn!!INN in front", strings.HasPrefix(path, want),
		fmt.Sprintf("Path: %s; want a prefix %s (RFC 5537 section 3.2.1)", path, want))

	if response := waitStat(t, setup.INNReader, fromGonn, 223, relayWait); response.Code != 223 {
		t.Fatalf("gonn's article at INN: %s", response)
	}
	path = headerOf(t, setup.INNReader(t), fromGonn, "Path")
	identities := strings.Split(path, "!")
	once := strings.Count("!"+path+"!", "!"+gonnSite.Identity+"!") == 1
	check(t, "path: an article from gonn reaches INN with gonn's identity once, after INN's",
		once && len(identities) > 2 && identities[0] == innSite.Identity,
		fmt.Sprintf("Path: %s (RFC 5537 section 3.2.1)", path))
}

// headerOf returns the first header field of that name in the article,
// unfolded, from HEAD on the client's session.
func headerOf(t *testing.T, client *Client, id, name string) string {
	t.Helper()
	defer client.Close()
	response, err := client.Command("HEAD " + id)
	if err != nil {
		t.Fatalf("HEAD %s: %v", id, err)
	}
	if response.Code != 221 {
		t.Fatalf("HEAD %s: %s", id, response)
	}
	lines, err := client.ReadLines()
	if err != nil {
		t.Fatalf("HEAD %s: %v", id, err)
	}
	value, found := "", false
	for _, line := range lines {
		switch {
		case found && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")):
			value += strings.TrimLeft(line, " \t")
		case found:
			return value
		case hasHeaderName(line, name):
			value, found = strings.TrimSpace(line[len(name)+1:]), true
		}
	}
	return value
}
