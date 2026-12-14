package tests

import (
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gonn/internal/management"
	"gonn/internal/outbound"
	"gonn/internal/queue"
	"gonn/internal/site"
	"gonn/internal/sitefile"
)

func TestSubscriptionStartupRecoversFromInvalidSources(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureBidirectionalInbound(t, binary, site)
	configureSubscriptionPeer(t, binary, site)
	runSubscriptionCLI(t, binary, site, true, "limit", "down", "comp.*")
	runSubscriptionCLI(t, binary, site, true, "request", "down", "comp.original")
	controlTestCommand(t, binary, site, true, "operator", "config", "set", "management.address", "127.0.0.1:0")
	controlTestCommand(t, binary, site, true, "operator", "config", "set", "management.enabled", "true")
	stop()

	dir := filepath.Join(site, "peers", "down")
	const badAllowed = "groups: ["
	writeSubscriptionFixture(t, filepath.Join(dir, management.PeerAllowedFile), badAllowed)
	writeSubscriptionFixture(t, filepath.Join(dir, management.PeerRequestedFile), "groups: comp..bad\n")
	stop = startControlTestDaemon(t, binary, site)
	defer stop()

	allowed, requested, effective := activeSubscription(t, binary, site)
	if allowed != "comp.*" || requested != "comp.original" {
		t.Fatalf("startup showed invalid source values: %q / %q", allowed, requested)
	}
	checkEffective(t, effective, true, "comp.original")
	controlTestCommand(t, binary, site, false, "reload")

	status := controlTestCommand(t, binary, site, true, "stats")
	client, endpoint := subscriptionFixtureHTTP(t, site, status)
	before := getSubscriptionFixture(t, client, endpoint)
	reply, err := requestSubscription(t.Context(), client, http.MethodPut, endpoint, before.tag,
		strings.NewReader(`{"requested":"comp.repaired,local.outside"}`))
	if err != nil || reply.status != http.StatusOK {
		t.Fatalf("PUT after recovery = %d, %v: %s", reply.status, err, reply.body)
	}
	view, _ := decodeSubscriptionReply(t, reply)
	if view.Effective != (management.EffectiveSubscriptionFile{Allowed: "comp.*", Requested: "comp.repaired,local.outside"}) {
		t.Fatalf("recovered subscription updated using wrong policy: %+v", view)
	}
	if after := readSubscriptionFixture(t, filepath.Join(dir, management.PeerAllowedFile)); after != badAllowed {
		t.Fatalf("HTTPS request overwrote the staged operator limit: %q", after)
	}
	controlTestCommand(t, binary, site, false, "reload")
}

func TestRejectedReloadKeepsEffectiveSubscriptionFiles(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	siteDir := shortControlTestDir(t)
	initControlTestSite(t, binary, siteDir)
	defer startControlTestDaemon(t, binary, siteDir)()
	control := func(success bool, args ...string) string {
		t.Helper()
		return controlTestCommand(t, binary, siteDir, success, args...)
	}
	configureIHAVEPeer(t, binary, siteDir)
	configureBidirectionalInbound(t, binary, siteDir)
	configureSubscriptionPeer(t, binary, siteDir)
	control(true, "operator", "group", "add", "local.old")
	control(true, "operator", "config", "set", "management.address", "127.0.0.1:0")
	control(true, "operator", "config", "set", "management.enabled", "true")
	control(true, "operator", "config", "set", "reader.implicit-tls", "127.0.0.1:0")
	control(true, "operator", "config", "set", "reader.starttls", "127.0.0.1:0")
	control(true, "operator", "config", "set", "reader.enabled", "true")
	secret := filepath.Join(t.TempDir(), "password")
	writeSubscriptionFixture(t, secret, "fixture-password\n")
	control(true, "peer", "outbound", "set", "z-last", "127.0.0.1:1", "fixture", "--password-file", secret)
	for _, action := range []string{"limit", "request"} {
		runSubscriptionCLI(t, binary, siteDir, true, action, "down", "local.old")
	}
	status := control(true, "stats")
	client, endpoint := subscriptionFixtureHTTP(t, siteDir, status)
	baseline := getSubscriptionFixture(t, client, endpoint)
	beforeCfg, err := site.Read(siteDir)
	if err != nil {
		t.Fatal(err)
	}

	dir := filepath.Join(siteDir, "peers", "down")
	effectiveFile := filepath.Join(dir, management.PeerEffectiveFile)
	lastEffective := readSubscriptionFixture(t, effectiveFile)
	writeSubscriptionFixture(t, filepath.Join(dir, management.PeerAllowedFile), "groups: local.new\n")
	writeSubscriptionFixture(t, filepath.Join(dir, management.PeerRequestedFile), "groups: local.new\n")

	blocked, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer blocked.Close()
	address := blocked.Addr().String()
	var accepted []string
	for _, failure := range []struct {
		name   string
		change func(*site.Config)
	}{
		{"certificate", func(cfg *site.Config) { cfg.TLS.Key = "missing.pem" }},
		{"transit", func(cfg *site.Config) { cfg.Transit.Implicit = address }},
		{"reader", func(cfg *site.Config) { cfg.Reader.Implicit = address }},
		{"management", func(cfg *site.Config) { cfg.Management.Address = address }},
	} {
		t.Run(failure.name, func(t *testing.T) {
			cfg := beforeCfg
			failure.change(&cfg)
			if err := sitefile.ReplaceYAML(sitefile.Path(siteDir, site.File), cfg); err != nil {
				t.Fatal(err)
			}
			controlTestCommand(t, binary, siteDir, false, "reload")
			if after := readSubscriptionFixture(t, effectiveFile); after != lastEffective {
				t.Fatalf("failed %s prepare published an effective policy: %q", failure.name, after)
			}
			if after := controlTestCommand(t, binary, siteDir, true, "stats"); statsListeners(after) != statsListeners(status) {
				t.Fatalf("failed %s prepare changed listeners: %q", failure.name, after)
			}
			after := getSubscriptionFixture(t, client, endpoint)
			if after.tag != baseline.tag || string(after.body) != string(baseline.body) {
				t.Fatalf("failed %s prepare changed the active subscription: %+v", failure.name, after)
			}
			feed, reader := dialIHAVEPeer(t, binary, siteDir)
			defer feed.Close()
			id := "<reload-" + failure.name + "@fixture.test>"
			offerArticle(t, feed, reader, id, ihaveArticle(id, "local.old", time.Now(), "", "fixture\r\n"), 235)
			accepted = append(accepted, id)
		})
	}
	outbox, err := queue.Open(t.Context(), filepath.Join(dir, outbound.QueueFile))
	if err != nil {
		t.Fatal(err)
	}
	defer outbox.Close()
	entries, err := outbox.Newest(t.Context(), time.Time{}, 20)
	if err != nil {
		t.Fatal(err)
	}
	var queued []string
	for _, entry := range entries {
		queued = append(queued, entry.MessageID)
	}
	slices.Sort(accepted)
	slices.Sort(queued)
	if !slices.Equal(accepted, queued) {
		t.Fatalf("routing after rejected reloads = %v, want %v", queued, accepted)
	}

	t.Run("later-peer-file", func(t *testing.T) {
		lastFile := filepath.Join(siteDir, "peers", "z-last", management.PeerEffectiveFile)
		if err := os.Remove(lastFile); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(lastFile, 0700); err != nil {
			t.Fatal(err)
		}
		defer os.Remove(lastFile)

		candidate, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		cfg := beforeCfg
		cfg.Management.Address = candidate.Addr().String()
		candidate.Close()
		if err := sitefile.ReplaceYAML(sitefile.Path(siteDir, site.File), cfg); err != nil {
			t.Fatal(err)
		}
		controlTestCommand(t, binary, siteDir, false, "reload")
		if after := readSubscriptionFixture(t, effectiveFile); after != lastEffective {
			t.Fatalf("a later peer's invalid destination partially published changes: %q", after)
		}
		orphans, err := filepath.Glob(filepath.Join(dir, "."+management.PeerEffectiveFile+".tmp-*"))
		if err != nil || len(orphans) > 0 {
			t.Fatalf("failed publication left staged files: %v (%v)", orphans, err)
		}
		if after := controlTestCommand(t, binary, siteDir, true, "stats"); statsListeners(after) != statsListeners(status) {
			t.Fatalf("failed subscription staging changed listeners: %q", after)
		}
		released, err := net.Listen("tcp", cfg.Management.Address)
		if err != nil {
			t.Fatalf("prepared management listener remained bound: %v", err)
		}
		released.Close()
	})
	if err := sitefile.ReplaceYAML(sitefile.Path(siteDir, site.File), beforeCfg); err != nil {
		t.Fatal(err)
	}
	control(true, "reload")
	if got := getSubscriptionFixture(t, client, endpoint); got.tag == baseline.tag {
		t.Fatal("successful reload did not change the subscription")
	}
}

func subscriptionFixtureHTTP(t *testing.T, site, status string) (*http.Client, string) {
	t.Helper()
	transport := &http.Transport{TLSClientConfig: transitTestCertificate(t, site), DisableKeepAlives: true}
	t.Cleanup(transport.CloseIdleConnections)
	client := &http.Client{Transport: transport, Timeout: daemonGuard()}
	return client, "https://" + transitTestAddress(t, status, "management HTTPS") + "/api/v1/peers/down/subscription"
}

func getSubscriptionFixture(t *testing.T, client *http.Client, endpoint string) subscriptionHTTPReply {
	t.Helper()
	reply, err := requestSubscription(t.Context(), client, http.MethodGet, endpoint, "", nil)
	if err != nil || reply.status != http.StatusOK {
		t.Fatalf("GET subscription = %d, %v: %s", reply.status, err, reply.body)
	}
	return reply
}

func writeSubscriptionFixture(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func readSubscriptionFixture(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
