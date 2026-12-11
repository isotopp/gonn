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
	"gonn/internal/queue"
)

func TestSubscriptionAPISerializesConditionalUpdatesAndRoutesNewArrivals(t *testing.T) {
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
		clients[i] = &http.Client{Transport: transport, Timeout: 8 * time.Second}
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
	put("", `{"requested":"local.alpha"}`, http.StatusPreconditionRequired)
	put("*", `{"requested":"local.alpha"}`, http.StatusPreconditionFailed)
	put("W/"+etag, `{"requested":"local.alpha"}`, http.StatusPreconditionFailed)
	put(etag+", "+etag, `{"requested":"local.alpha"}`, http.StatusPreconditionFailed)
	put(etag, `{"requested":"local.alpha","allowed":"*"}`, http.StatusBadRequest)
	put(etag, `{"requested":"local.alpha","requested":"local.beta"}`, http.StatusBadRequest)
	if unchanged, tag := get(clients[1]); unchanged != current || tag != etag {
		t.Fatalf("rejected edits changed the subscription: %+v, %q", unchanged, tag)
	}

	conn, reader := dialIHAVEPeer(t, binary, site)
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		t.Fatal(err)
	}
	ingest := func(id, group string) {
		t.Helper()
		offerArticle(t, conn, reader, id, ihaveArticle(id, group, time.Now(), "", "subscription routing fixture\r\n"), 235)
	}
	const queuedBefore = "<queued-before-edit@example.net>"
	ingest(queuedBefore, "local.before")
	outbox, err := queue.Open(t.Context(), filepath.Join(site, "peers", "down", outbound.QueueFile))
	if err != nil {
		t.Fatal(err)
	}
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
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	candidates := []string{"local.alpha,local.future", "local.beta,local.future"}
	type saveResult struct {
		index int
		reply subscriptionHTTPReply
		err   error
	}
	saves := make(chan saveResult, 2)
	for i, candidate := range candidates {
		payload := &blockedSubscriptionBody{reader: strings.NewReader(fmt.Sprintf(`{"requested":%q}`, candidate)), started: started, release: release}
		go func() {
			reply, err := requestSubscription(t.Context(), clients[i], http.MethodPut, endpoint, etag, payload)
			saves <- saveResult{index: i, reply: reply, err: err}
		}()
	}
	for range candidates {
		select {
		case <-started:
		case early := <-saves:
			t.Fatalf("request finished before both start transmitting: %+v", early)
		case <-time.After(daemonWait(5 * time.Second)):
			t.Fatal("concurrent PUT request did not begin transmission")
		}
	}
	unblock()
	winning := -1
	var winnerView management.SubscriptionView
	var winnerETag string
	conflicts := 0
	for range candidates {
		save := <-saves
		if save.err != nil {
			t.Fatal(save.err)
		}
		switch save.reply.status {
		case http.StatusOK:
			if winning != -1 {
				t.Fatal("both requests using the same ETag succeeded")
			}
			winning = save.index
			winnerView, winnerETag = decodeSubscriptionReply(t, save.reply)
		case http.StatusPreconditionFailed:
			conflicts++
		default:
			t.Fatalf("save returned %d: %s", save.reply.status, save.reply.body)
		}
	}
	if winning < 0 || conflicts != 1 || winnerETag == etag || winnerView.Requested != candidates[winning] {
		t.Fatalf("expected one saved request and one conflict, got winner=%d view=%+v ETag=%q conflicts=%d", winning, winnerView, winnerETag, conflicts)
	}
	if fresh, freshTag := get(clients[0]); fresh != winnerView || freshTag != winnerETag {
		t.Fatalf("GET didn't return the winning representation: %+v, %q", fresh, freshTag)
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
	wantEffective := management.EffectiveSubscriptionFile{Allowed: initialLimit, Requested: candidates[winning]}
	if winnerView.Effective != wantEffective {
		t.Fatalf("winning effective representation = %+v, want %+v", winnerView.Effective, wantEffective)
	}
	if data, err := os.ReadFile(allowedFile); err != nil || string(data) != stagedLimit {
		t.Fatalf("requested edit modified the staged administrator limit: %q, %v", data, err)
	}
	checkPersisted("requested.yaml", management.SubscriptionPatterns{Groups: candidates[winning]})
	checkPersisted("effective.yaml", wantEffective)

	winGroup, _, _ := strings.Cut(candidates[winning], ",")
	loseGroup, _, _ := strings.Cut(candidates[1-winning], ",")
	const queuedWinner = "<queued-for-winning-edit@example.net>"
	ingest(queuedWinner, winGroup)
	ingest("<not-queued-for-losing-edit@example.net>", loseGroup)
	ingest("<not-queued-for-disallowed-request@example.net>", "local.future")
	ingest("<not-queued-for-previous-edit@example.net>", "local.before")
	queued(queuedBefore, queuedWinner)

	controlTestCommand(t, binary, site, true, "peer", "subscription", "limit", "down", "local.future")
	put(winnerETag, `{"requested":"local.before"}`, http.StatusPreconditionFailed)
	afterLimit, limitETag := get(clients[1])
	if limitETag == winnerETag || afterLimit.Allowed != "local.future" || afterLimit.Requested != candidates[winning] ||
		afterLimit.Effective != (management.EffectiveSubscriptionFile{Allowed: "local.future", Requested: candidates[winning]}) {
		t.Fatalf("admin limit did not invalidate the stale edit: %+v, %q", afterLimit, limitETag)
	}
	checkPersisted("requested.yaml", management.SubscriptionPatterns{Groups: candidates[winning]})
	checkPersisted("effective.yaml", afterLimit.Effective)
	const queuedFuture = "<queued-after-admin-limit@example.net>"
	ingest(queuedFuture, "local.future")
	ingest("<not-queued-after-admin-limit@example.net>", winGroup)
	queued(queuedBefore, queuedWinner, queuedFuture)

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

	checkEffectiveGroups := func(method, tag string, body io.Reader, want ...string) string {
		t.Helper()
		reply, err := requestSubscription(t.Context(), clients[0], method, endpoint, tag, body)
		if err != nil || reply.status != http.StatusOK {
			t.Fatalf("%s subscription = %d, %v: %s", method, reply.status, err, reply.body)
		}
		var view management.SubscriptionAPIView
		if err := json.Unmarshal(reply.body, &view); err != nil {
			t.Fatal(err)
		}
		if view.EffectiveGroups == nil || !slices.Equal(view.EffectiveGroups, want) {
			t.Fatalf("%s effective groups = %#v; want %v", method, view.EffectiveGroups, want)
		}
		return reply.tag
	}
	checkEffectiveGroups(http.MethodGet, "", nil)
	controlTestCommand(t, binary, site, true, "peer", "subscription", "limit", "down", "local.*,!local.beta")
	_, tag := get(clients[0])
	tag = checkEffectiveGroups(http.MethodPut, tag, strings.NewReader(`{"requested":"local.*,!local.alpha"}`), "local.before", "local.future")
	if got := checkEffectiveGroups(http.MethodGet, "", nil, "local.before", "local.future"); got != tag {
		t.Fatalf("GET and PUT returned different ETags for the same selected groups")
	}
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.new")
	newTag := checkEffectiveGroups(http.MethodGet, "", nil, "local.before", "local.future", "local.new")
	if newTag == tag {
		t.Fatal("adding a matching carried group did not change the ETag")
	}
	put(tag, `{"requested":"local.before"}`, http.StatusPreconditionFailed)
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "other.new")
	if got := checkEffectiveGroups(http.MethodGet, "", nil, "local.before", "local.future", "local.new"); got != newTag {
		t.Fatal("adding a nonmatching carried group changed the ETag")
	}
}

type blockedSubscriptionBody struct {
	reader  *strings.Reader
	started chan<- struct{}
	release <-chan struct{}
	once    sync.Once
}

func (b *blockedSubscriptionBody) Read(p []byte) (int, error) {
	b.once.Do(func() {
		b.started <- struct{}{}
		<-b.release
	})
	return b.reader.Read(p)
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
