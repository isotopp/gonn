//go:build conformance

package conformance

import (
	"fmt"
	"testing"
	"time"
)

// The smoke checks of inn-setup.md: articles cross in both directions,
// local.blocked stays where it was posted, and a re-offer is refused.

const (
	relayWait    = 60 * time.Second
	pollInterval = 2 * time.Second
	// blockedWait is how long an article must have had to be relayed
	// before its absence counts, as in the first smoke check.
	blockedWait = 10 * time.Second
)

// waitStat sends STAT for the Message-ID on a fresh session until the code
// is want or the wait is over, and returns the last reply. A fresh session
// for each try sees articles that arrived after it would have started.
func waitStat(t *testing.T, dial func(*testing.T) *Client, id string, want int, within time.Duration) Response {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		response := stat(t, dial(t), id)
		if response.Code == want || time.Now().After(deadline) {
			return response
		}
		time.Sleep(pollInterval)
	}
}

func stat(t *testing.T, client *Client, id string) Response {
	t.Helper()
	defer client.Close()
	response, err := client.Command("STAT " + id)
	if err != nil {
		t.Fatalf("STAT %s: %v", id, err)
	}
	return response
}

func inHistory(t *testing.T, setup *Setup, id string) bool {
	t.Helper()
	found, err := setup.INN.InHistory(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func takeThis(t *testing.T, client *Client, id string, article []byte) Response {
	t.Helper()
	response, err := client.TakeThis(id, article)
	if err != nil {
		t.Fatalf("TAKETHIS %s: %v", id, err)
	}
	return response
}

func post(t *testing.T, client *Client, article []byte) Response {
	t.Helper()
	response, err := client.Post(article)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	return response
}

// An article taken by gonn's transit service reaches INN (RFC 4644 section
// 2.5: 239 accepts it).
func TestSmokeGonnToINN(t *testing.T) {
	setup := requireSetup(t)
	t.Parallel()
	id, article := testArticle("local.one", "smoke-g2i")
	response := takeThis(t, setup.GonnTransit(t), id, article)
	check(t, "smoke: TAKETHIS to gonn, local.one", response.Code == 239, response.String())
	if response.Code != 239 {
		return
	}
	response = waitStat(t, setup.INNReader, id, 223, relayWait)
	check(t, "smoke: gonn relays to INN, STAT at INN", response.Code == 223, response.String())
	check(t, "smoke: gonn's article in INN's history", inHistory(t, setup, id), id)
}

// An article posted to INN's nnrpd reaches gonn's reader (RFC 3977 section
// 6.3.1: 240 accepts the post).
func TestSmokeINNToGonn(t *testing.T) {
	setup := requireSetup(t)
	t.Parallel()
	id, article := testArticle("local.two", "smoke-i2g")
	response := post(t, setup.INNReader(t), article)
	check(t, "smoke: POST to INN, local.two", response.Code == 240, response.String())
	if response.Code != 240 {
		return
	}
	check(t, "smoke: INN's post in INN's history", inHistory(t, setup, id), id)
	response = waitStat(t, setup.GonnReader, id, 223, relayWait)
	check(t, "smoke: INN relays to gonn, STAT at gonn", response.Code == 223, response.String())
}

// local.blocked is carried by both sites but fed by neither. Each blocked
// article is followed by one to local.one; once that one has arrived, and
// blockedWait has passed, the blocked one would have arrived too.
func TestSmokeBlockedNotRelayed(t *testing.T) {
	setup := requireSetup(t)
	t.Parallel()
	start := time.Now()
	blockedAtGonn, blockedGonnArticle := testArticle("local.blocked", "smoke-blk-g")
	markerAtGonn, markerGonnArticle := testArticle("local.one", "smoke-blk-g-marker")
	blockedAtINN, blockedINNArticle := testArticle("local.blocked", "smoke-blk-i")
	markerAtINN, markerINNArticle := testArticle("local.one", "smoke-blk-i-marker")

	transit := setup.GonnTransit(t)
	response := takeThis(t, transit, blockedAtGonn, blockedGonnArticle)
	check(t, "smoke: TAKETHIS to gonn, local.blocked", response.Code == 239, response.String())
	response = takeThis(t, transit, markerAtGonn, markerGonnArticle)
	check(t, "smoke: TAKETHIS to gonn, local.one after local.blocked", response.Code == 239, response.String())
	response = post(t, setup.INNReader(t), blockedINNArticle)
	check(t, "smoke: POST to INN, local.blocked", response.Code == 240, response.String())
	response = post(t, setup.INNReader(t), markerINNArticle)
	check(t, "smoke: POST to INN, local.one after local.blocked", response.Code == 240, response.String())
	if t.Failed() {
		return
	}

	response = waitStat(t, setup.INNReader, markerAtGonn, 223, relayWait)
	check(t, "smoke: gonn relays the local.one article that follows", response.Code == 223, response.String())
	response = waitStat(t, setup.GonnReader, markerAtINN, 223, relayWait)
	check(t, "smoke: INN relays the local.one article that follows", response.Code == 223, response.String())
	if t.Failed() {
		return
	}
	time.Sleep(time.Until(start.Add(blockedWait)))
	response = stat(t, setup.INNReader(t), blockedAtGonn)
	check(t, "smoke: gonn does not relay local.blocked, STAT at INN", response.Code == 430, response.String())
	found := inHistory(t, setup, blockedAtGonn)
	check(t, "smoke: gonn's local.blocked article not in INN's history", !found, fmt.Sprintf("%s found: %v", blockedAtGonn, found))
	response = stat(t, setup.GonnReader(t), blockedAtINN)
	check(t, "smoke: INN does not relay local.blocked, STAT at gonn", response.Code == 430, response.String())
}

// gonn refuses an article it has: TAKETHIS gets 439 and CHECK 438 (RFC 4644
// sections 2.4 and 2.5).
func TestSmokeReofferRefused(t *testing.T) {
	setup := requireSetup(t)
	t.Parallel()
	id, article := testArticle("local.one", "smoke-reoffer")
	transit := setup.GonnTransit(t)
	response := takeThis(t, transit, id, article)
	check(t, "smoke: TAKETHIS to gonn, first offer", response.Code == 239, response.String())
	response = takeThis(t, transit, id, article)
	check(t, "smoke: TAKETHIS to gonn, second offer", response.Code == 439, response.String())
	response, err := transit.Command("CHECK " + id)
	if err != nil {
		t.Fatalf("CHECK: %v", err)
	}
	check(t, "smoke: CHECK of an article gonn has", response.Code == 438, response.String())
}
