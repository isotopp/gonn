package tests

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"gonn/internal/management"
	"gonn/internal/outbound"
)

// TestSubscriptionAPISerializesConditionalUpdatesAndRoutesNewArrivals is
// the end-to-end test of the subscription API: a save over TLS routes new
// arrivals, an operator's limit invalidates its ETag, and a restart keeps
// the last complete effective subscription. The If-Match rules, the body
// shapes, concurrent saves and the ETag of the carried groups are tested
// in internal/management.
func TestSubscriptionAPISerializesConditionalUpdatesAndRoutesNewArrivals(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	t.Cleanup(stop)
	configureIHAVEPeer(t, binary, site)
	configureBidirectionalInbound(t, binary, site)
	setDownstream(t, binary, site, "127.0.0.1:1")

	const initialLimit = "local.before,local.alpha,local.beta"
	controlTestCommand(t, binary, site, true, "peer", "subscription", "limit", "down", initialLimit)
	controlTestCommand(t, binary, site, true, "peer", "subscription", "request", "down", "local.before")
	controlTestCommand(t, binary, site, true, "operator", "config", "set", "management.address", "127.0.0.1:0")
	controlTestCommand(t, binary, site, true, "operator", "config", "set", "management.enabled", "true")
	for _, name := range []string{"local.before", "local.alpha", "local.beta", "local.future"} {
		controlTestCommand(t, binary, site, true, "operator", "group", "add", name)
	}
	status := controlTestCommand(t, binary, site, true, "stats")
	endpoint := "https://" + transitTestAddress(t, status, "management HTTPS") + "/api/v1/peers/down/subscription"

	clients := make([]*http.Client, 2)
	for i := range clients {
		transport := &http.Transport{TLSClientConfig: transitTestCertificate(t, site), DisableKeepAlives: true}
		t.Cleanup(transport.CloseIdleConnections)
		clients[i] = &http.Client{Transport: transport, Timeout: daemonGuard()}
	}
	get := func(client *http.Client) (management.SubscriptionView, string) {
		t.Helper()
		reply, err := requestSubscription(t.Context(), client, http.MethodGet, endpoint, "", nil)
		if err != nil || reply.status != http.StatusOK {
			t.Fatalf("GET subscription = %d, %v: %s", reply.status, err, reply.body)
		}
		return decodeSubscriptionReply(t, reply)
	}
	current, etag := get(clients[0])
	if current.Allowed != initialLimit || current.Requested != "local.before" {
		t.Fatalf("wrong initial subscription representation: %+v", current)
	}

	put := func(tag, json string, want int) {
		t.Helper()
		reply, err := requestSubscription(t.Context(), clients[0], http.MethodPut, endpoint, tag, strings.NewReader(json))
		if err != nil || reply.status != want {
			t.Fatalf("PUT with If-Match %q = %d, %v; want %d: %s", tag, reply.status, err, want, reply.body)
		}
	}

	conn, reader := dialIHAVEPeer(t, binary, site)
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(daemonGuard())); err != nil {
		t.Fatal(err)
	}
	ingest := func(id, group string) {
		t.Helper()
		offerArticle(t, conn, reader, id, ihaveArticle(id, group, time.Now(), "", "subscription routing fixture\r\n"), 235)
	}
	const queuedBefore = "<queued-before-edit@example.net>"
	ingest(queuedBefore, "local.before")
	outbox := openDaemonQueue(t, filepath.Join(site, "peers", "down", outbound.QueueFile))
	defer outbox.Close()
	queued := func(want ...string) {
		t.Helper()
		entries, err := outbox.Newest(t.Context(), time.Time{}, 20)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, entry := range entries {
			ids = append(ids, entry.MessageID)
		}
		slices.Sort(ids)
		slices.Sort(want)
		if !slices.Equal(ids, want) {
			t.Fatalf("outbound queue = %v, want %v", ids, want)
		}
	}
	queued(queuedBefore)

	// Until an operator reloads it, a hand edit is separate from the active limit.
	allowedFile := filepath.Join(site, "peers", "down", "allowed.yaml")
	const stagedLimit = "groups: local.future\n"
	if err := os.WriteFile(allowedFile, []byte(stagedLimit), 0o600); err != nil {
		t.Fatal(err)
	}
	const saved = "local.alpha,local.future"
	reply, err := requestSubscription(t.Context(), clients[0], http.MethodPut, endpoint, etag, strings.NewReader(`{"requested":"`+saved+`"}`))
	if err != nil || reply.status != http.StatusOK {
		t.Fatalf("PUT subscription = %d, %v: %s", reply.status, err, reply.body)
	}
	savedView, savedETag := decodeSubscriptionReply(t, reply)
	wantEffective := management.EffectiveSubscriptionFile{Allowed: initialLimit, Requested: saved}
	if savedView.Requested != saved || savedView.Effective != wantEffective {
		t.Fatalf("saved representation = %+v, want requested %q and effective %+v", savedView, saved, wantEffective)
	}

	checkPersisted := func(filename string, expected any) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(site, "peers", "down", filename))
		if err != nil {
			t.Fatal(err)
		}
		switch expected := expected.(type) {
		case management.SubscriptionPatterns:
			var got management.SubscriptionPatterns
			if err := yaml.Unmarshal(data, &got); err != nil || got != expected {
				t.Fatalf("%s = %+v, %v; want %+v", filename, got, err, expected)
			}
		case management.EffectiveSubscriptionFile:
			var got management.EffectiveSubscriptionFile
			if err := yaml.Unmarshal(data, &got); err != nil || got != expected {
				t.Fatalf("%s = %+v, %v; want %+v", filename, got, err, expected)
			}
		}
	}
	const queuedSaved = "<queued-for-saved-edit@example.net>"
	ingest(queuedSaved, "local.alpha")
	ingest("<not-queued-outside-the-request@example.net>", "local.beta")
	ingest("<not-queued-for-disallowed-request@example.net>", "local.future")
	ingest("<not-queued-for-previous-edit@example.net>", "local.before")
	queued(queuedBefore, queuedSaved)

	controlTestCommand(t, binary, site, true, "peer", "subscription", "limit", "down", "local.future")
	afterLimit, limitETag := get(clients[1])
	if limitETag == savedETag || afterLimit.Allowed != "local.future" || afterLimit.Requested != saved ||
		afterLimit.Effective != (management.EffectiveSubscriptionFile{Allowed: "local.future", Requested: saved}) {
		t.Fatalf("admin limit did not invalidate the stale edit: %+v, %q", afterLimit, limitETag)
	}
	checkPersisted("requested.yaml", management.SubscriptionPatterns{Groups: saved})
	checkPersisted("effective.yaml", afterLimit.Effective)
	const queuedFuture = "<queued-after-admin-limit@example.net>"
	ingest(queuedFuture, "local.future")
	ingest("<not-queued-after-admin-limit@example.net>", "local.alpha")
	queued(queuedBefore, queuedSaved, queuedFuture)

	// Restart restores the last complete effective file. A subsequent HTTPS
	// edit must still use that limit while a staged source limit awaits reload.
	if err := os.WriteFile(allowedFile, []byte("groups: local.before\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stop()
	t.Cleanup(startControlTestDaemon(t, binary, site))
	status = controlTestCommand(t, binary, site, true, "stats")
	endpoint = "https://" + transitTestAddress(t, status, "management HTTPS") + "/api/v1/peers/down/subscription"
	active, restartETag := get(clients[0])
	if active.Allowed != "local.before" || active.Effective != afterLimit.Effective {
		t.Fatalf("restart did not preserve the last complete effective subscription: %+v", active)
	}
	put(restartETag, `{"requested":"local.alpha"}`, http.StatusOK)
	afterRestart, _ := get(clients[0])
	if afterRestart.Allowed != "local.before" || afterRestart.Requested != "local.alpha" ||
		afterRestart.Effective != (management.EffectiveSubscriptionFile{Allowed: "local.future", Requested: "local.alpha"}) {
		t.Fatalf("HTTPS edit activated the staged administrator limit: %+v", afterRestart)
	}
	checkPersisted("effective.yaml", afterRestart.Effective)
}

type subscriptionHTTPReply struct {
	status int
	tag    string
	body   []byte
}

func requestSubscription(ctx context.Context, client *http.Client, method, endpoint, tag string, body io.Reader) (subscriptionHTTPReply, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return subscriptionHTTPReply{}, err
	}
	req.SetBasicAuth("down-inbound", "fixture-downstream-inbound")
	if tag != "" {
		req.Header.Set("If-Match", tag)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return subscriptionHTTPReply{}, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	return subscriptionHTTPReply{status: resp.StatusCode, tag: resp.Header.Get("ETag"), body: data}, err
}

func decodeSubscriptionReply(t *testing.T, reply subscriptionHTTPReply) (management.SubscriptionView, string) {
	t.Helper()
	var view management.SubscriptionView
	if err := json.Unmarshal(reply.body, &view); err != nil {
		t.Fatal(err)
	}
	if expected := fmt.Sprintf("\"%x\"", sha256.Sum256(reply.body)); reply.tag != expected {
		t.Fatalf("strong ETag = %q, want hash of the received bytes %q", reply.tag, expected)
	}
	return view, reply.tag
}
