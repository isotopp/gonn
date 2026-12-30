package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// An article that a peer sends and another one gets shows up in the statistics of both:
// for the sender in those of the site, and for the other also in its own. A gonnfaults
// build takes the samples of the history when the test says so, and not each minute.
func TestADeliveredArticleIsInThePeersStatistics(t *testing.T) {
	t.Parallel()
	binary, site := buildFaultsTestBinary(t), shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	fixture := newDownstreamFixture(t, false, nil)
	t.Cleanup(startControlTestDaemon(t, binary, site))
	gonn := func(args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, site, true, args...)
	}
	configureIHAVEPeer(t, binary, site)
	gonn("group", "add", "local.carried")
	setDownstream(t, binary, site, fixture.address, "--tls-ca", fixture.ca, "--tls-name", "localhost")
	configureBidirectionalInbound(t, binary, site)
	subscribeDownstream(t, binary, site)
	samples := 0
	sample := func() {
		samples++
		setFaults(t, site, fmt.Sprintf("samples %d", samples))
	}
	gonn("config", "set", "web.address", "127.0.0.1:0")
	gonn("config", "set", "web.enabled", "true")

	type series struct {
		Now    *float64
		Values []*float64
	}
	type statistics struct {
		Peer struct {
			Inbound  *struct{ Paused bool }
			Outbound *struct {
				Paused                         bool
				Accepted, Waiting, Connections series
			}
		}
		Site struct{ Accepted, AcceptedBytes series }
	}
	transport := &http.Transport{TLSClientConfig: transitTestCertificate(t, site), DisableKeepAlives: true}
	client := &http.Client{Transport: transport, Timeout: daemonGuard()}
	address := "https://" + transitTestAddress(t, gonn("stats"), "management HTTPS") + "/peers/api/v1/"
	ask := func(peer, name, secret string) (out statistics, text string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address+peer+"/statistics?period=hour", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.SetBasicAuth(name, secret)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var raw json.RawMessage
		if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("the statistics of %s: %d %s, %v", peer, resp.StatusCode, raw, err)
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out, string(raw)
	}
	down := func() (statistics, string) { return ask("down", "down-inbound", "fixture-downstream-inbound") }

	// A rate needs two samples that know the peer.
	waitUntil(t, "a history without articles", func() (bool, any) {
		sample()
		got, text := down()
		if got.Peer.Outbound == nil || got.Peer.Outbound.Paused || got.Peer.Inbound == nil {
			t.Fatalf("the directions: %s", text)
		}
		now := got.Peer.Outbound.Accepted.Now
		if now != nil && *now != 0 {
			t.Fatalf("the peer took an article before there was one: %s", text)
		}
		return now != nil && got.Site.Accepted.Now != nil, text
	})

	conn, reader := dialIHAVEPeer(t, binary, site)
	defer conn.Close()
	const id = "<counted@example.net>"
	offerArticle(t, conn, reader, id, ihaveArticle(id, "local.carried", time.Now(), "", "to be counted\r\n"), 235)
	if got := fixture.receive(t); got.kind != "article" || got.id != id {
		t.Fatalf("the downstream got %+v", got)
	}
	waitUntil(t, "the peer's answer in the counters", func() (bool, any) {
		stats := gonn("stats")
		return strings.Contains(stats, "outbound down accepted: 1\n"), stats
	})
	sample()
	waitUntil(t, "the article in the statistics", func() (bool, any) {
		got, text := down()
		values := got.Peer.Outbound.Accepted.Values
		some := false
		for _, value := range values {
			some = some || value != nil && *value > 0
		}
		return some && *got.Peer.Outbound.Accepted.Now > 0 && *got.Site.Accepted.Now > 0 && *got.Site.AcceptedBytes.Now > 0, text
	})
	sender, text := ask("upstream", "feed-login", "fixture-secret")
	if sender.Peer.Outbound != nil || sender.Peer.Inbound == nil || sender.Site.Accepted.Now == nil || *sender.Site.Accepted.Now <= 0 || strings.Contains(text, "down") {
		t.Errorf("the statistics of the sender: %s", text)
	}
}
