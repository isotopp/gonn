package main

import (
	"bufio"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"gonn/internal/groups"
	"gonn/internal/metadata"
	"gonn/internal/queue"
	"gonn/internal/spool"
)

func TestCancelPolicyAndAuthentication(t *testing.T) {
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	fixture := newDownstreamFixture(t, false, nil)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	defer stop()
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.carried")
	setDownstream(t, binary, site, "127.0.0.1:1", "--tls-ca", fixture.ca)
	subscribeDownstream(t, binary, site)

	in, reader := dialIHAVEPeer(t, binary, site)
	defer in.Close()
	article := func(id, groups, extra string) {
		t.Helper()
		offerArticle(t, in, reader, id, ihaveArticle(id, groups, time.Now(), extra, "withdrawal fixture\r\n"), 235)
	}
	const policyDenied = "<policy-denied@example.net>"
	article(policyDenied, "local.carried", "")
	article("<cancel-policy-denied@example.net>", "local.carried", "Control: cancel "+policyDenied+"\r\n")
	controlTestCommand(t, binary, site, true, "operator", "config", "set", "withdrawal.groups", "local.carried")

	const unlocked = "<unlocked@example.net>"
	const mismatched = "<mismatched@example.net>"
	const locked = "<locked@example.net>"
	keyText := base64.StdEncoding.EncodeToString([]byte("withdrawal test key"))
	valid := sha256.Sum256([]byte(keyText))
	different := sha512.Sum512([]byte("different encoded key text"))
	lock := "Cancel-Lock: future:abc sha512:" + base64.StdEncoding.EncodeToString(different[:]) +
		" (one matching lock is enough)\r\n sha256:" + base64.StdEncoding.EncodeToString(valid[:]) + "\r\n"

	article(unlocked, "local.carried,local.extra", "")
	article(mismatched, "local.carried,local.extra", "")
	article(locked, "local.carried,local.extra", lock)
	article("<cancel-unlocked@example.net>", "local.extra,local.carried", "Control: cancel "+unlocked+"\r\n")
	article("<cancel-mismatch@example.net>", "local.carried", "Control: cancel "+mismatched+"\r\n")
	article("<cancel-incorrect-key@example.net>", "local.carried,local.extra", "Control: cancel "+locked+"\r\nCancel-Key: sha256:d3Jvbmc=\r\n")

	db, err := metadata.Open(t.Context(), filepath.Join(site, "storage", "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Token(t.Context(), locked); err != nil {
		t.Fatalf("invalid key withdrew locked target: %v", err)
	}
	article("<cancel-locked@example.net>", "local.carried", "Control: cancel "+locked+"\r\nCancel-Key: future:abc (ignored) sha256:"+keyText+"\r\n")
	for _, id := range []string{unlocked, locked} {
		if _, err := db.Token(t.Context(), id); !errors.Is(err, spool.ErrUnavailable) {
			t.Fatalf("withdrawn target %s returned %v", id, err)
		}
		sendNNTPCommand(t, in, reader, "IHAVE "+id, 435)
	}
	for _, id := range []string{policyDenied, mismatched} {
		if _, err := db.Token(t.Context(), id); err != nil {
			t.Fatalf("preserved target %s returned %v", id, err)
		}
	}

	setDownstream(t, binary, site, fixture.address)
	want := []string{policyDenied, mismatched, "<cancel-policy-denied@example.net>", "<cancel-unlocked@example.net>",
		"<cancel-mismatch@example.net>", "<cancel-incorrect-key@example.net>", "<cancel-locked@example.net>"}
	var got []string
	for range want {
		event := fixture.receive(t)
		if event.kind != "article" {
			t.Fatalf("unexpected downstream result: %+v", event)
		}
		got = append(got, event.id)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("downstream articles = %v; want %v", got, want)
	}
	waitDownstreamQueueEmpty(t, site)
}

func TestPendingCancelSurvivesDaemonRestart(t *testing.T) {
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	defer stop()
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.carried")
	controlTestCommand(t, binary, site, true, "operator", "config", "set", "withdrawal.groups", "*")
	setDownstream(t, binary, site, "127.0.0.1:1")
	subscribeDownstream(t, binary, site)

	const target = "<pending-original@example.net>"
	const cancellation = "<pending-cancel@example.net>"
	in, reader := dialIHAVEPeer(t, binary, site)
	offerArticle(t, in, reader, cancellation,
		ihaveArticle(cancellation, "local.carried", time.Now(), "Control: cancel "+target+"\r\n", "withdraw\r\n"), 235)
	in.Close()
	stop()

	stop = sync.OnceFunc(startControlTestDaemon(t, binary, site))
	defer stop()
	in, reader = dialIHAVEPeer(t, binary, site)
	defer in.Close()
	offerArticle(t, in, reader, target, ihaveArticle(target, "local.carried", time.Now(), "", "arrived later\r\n"), 235)
	sendNNTPCommand(t, in, reader, "IHAVE "+target, 435)

	db, err := metadata.Open(t.Context(), filepath.Join(site, "storage", "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Token(t.Context(), target); !errors.Is(err, spool.ErrUnavailable) {
		t.Fatalf("target arriving after restart was available: %v", err)
	}
	if deadline, err := db.NextWithdrawalDeadline(t.Context()); err != nil || !deadline.IsZero() {
		t.Fatalf("resolved pending deadline = %v, %v", deadline, err)
	}
	delivery, err := queue.Open(t.Context(), filepath.Join(site, "peers", "down", "outbound.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer delivery.Close()
	if entries, err := delivery.Newest(t.Context(), time.Time{}, 10); err != nil || len(entries) != 1 || entries[0].MessageID != cancellation {
		t.Fatalf("withdrawn late target was enqueued: %v, %v", entries, err)
	}
}

func TestPendingCancelUsesOriginalDeadlineAndValidTargetAge(t *testing.T) {
	ctx := t.Context()
	site := t.TempDir()
	dir := filepath.Join(site, "storage")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := spool.Create(filepath.Join(dir, "default.cycbuff"), 64<<10); err != nil {
		t.Fatal(err)
	}
	storage, err := openStorage(site, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer storage.close()
	catalogue, err := groups.NewCatalogue([]groups.Group{{Name: "local.carried"}})
	if err != nil {
		t.Fatal(err)
	}
	s := &controlServer{site: site, cfg: defaultSite(), storage: storage, groups: catalogue}
	s.cfg.Withdrawal.Groups = "local.carried"
	clock := time.Date(2026, time.November, 29, 3, 14, 0, 0, time.UTC)
	start := clock
	open := func() *articleAdmission {
		t.Helper()
		admission, err := openArticleAdmission(ctx, s)
		if err != nil {
			t.Fatal(err)
		}
		admission.now = func() time.Time { return clock }
		s.admission = admission
		return admission
	}
	a := open()
	file := func(id string, at time.Time, headers string, expected transferDisposition) {
		t.Helper()
		raw := ihaveArticle(id, "local.carried", at, headers, "clock fixture\r\n")
		got, err := a.file(ctx, "upstream", id, []byte(raw))
		if got != expected {
			t.Fatalf("file %s = %v, %v; want %v", id, got, err, expected)
		}
	}
	const onTime = "<on-time@example.net>"
	const late = "<late@example.net>"
	file("<cancel-on-time@example.net>", start, "Control: cancel "+onTime+"\r\n", transferAccepted)
	file("<cancel-late@example.net>", start, "Control: cancel "+late+"\r\n", transferAccepted)
	if err := a.close(); err != nil {
		t.Fatal(err)
	}

	// A changed configured window applies only to newly received requests.
	s.cfg.Withdrawal.PendingWindow = 5 * time.Minute
	a = open()
	defer a.close()
	clock = start.Add(30 * time.Minute)
	if deadline, err := a.nextWithdrawalDeadline(ctx, clock); err != nil || !deadline.Equal(start.Add(time.Hour)) {
		t.Fatalf("stored deadline = %v, %v; want the original 1h deadline", deadline, err)
	}
	file(onTime, clock.Add(-91*24*time.Hour), "", transferRejected)
	file(onTime, clock, "", transferAccepted)
	if _, err := a.history.Token(ctx, onTime); !errors.Is(err, spool.ErrUnavailable) {
		t.Fatalf("pending request did not withdraw valid target after stale offer: %v", err)
	}

	clock = start.Add(time.Hour)
	// An arriving target must ignore an expired row even before the
	// background cleanup goroutine has had a chance to remove it.
	file(late, clock, "", transferAccepted)
	if _, err := a.history.Token(ctx, late); err != nil {
		t.Fatalf("target arriving at expired deadline was withdrawn: %v", err)
	}
	if deadline, err := a.nextWithdrawalDeadline(ctx, clock); err != nil || !deadline.IsZero() {
		t.Fatalf("request was not discarded at its deadline: %v, %v", deadline, err)
	}
}

func TestCancelBeforeDownstreamBodyRequestCompletes(t *testing.T) {
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	const target = "<withdraw-during-ihave@example.net>"
	const cancellation = "<cancel-during-ihave@example.net>"

	offered := make(chan error, 1)
	reply := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(reply) })
	first := true
	fixture := newDownstreamWireFixture(t, false, func(f downstreamFixture, conn net.Conn, reader *bufio.Reader) {
		if !first {
			f.serveIHAVE(conn, reader, nil)
			return
		}
		first = false
		if err := expectFixtureCommand(reader, "CAPABILITIES\r\n"); err != nil {
			offered <- err
			return
		}
		if _, err := io.WriteString(conn, "101 Capability list follows\r\nVERSION 2\r\nIHAVE\r\n.\r\n"); err != nil {
			offered <- err
			return
		}
		if err := expectFixtureCommand(reader, "IHAVE "+target+"\r\n"); err != nil {
			offered <- err
			return
		}
		offered <- nil
		<-reply
		if _, err := io.WriteString(conn, "335 Send article\r\n"); err != nil {
			f.events <- downstreamObservation{kind: "reply-error", err: err}
			return
		}
		if b, err := reader.ReadByte(); !errors.Is(err, io.EOF) {
			f.events <- downstreamObservation{kind: "unexpected-body", err: fmt.Errorf("byte %q, error %v", b, err)}
			return
		}
		f.events <- downstreamObservation{kind: "withdrawn-session-closed"}
	})
	t.Cleanup(unblock)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	defer stop()
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.carried")
	controlTestCommand(t, binary, site, true, "operator", "config", "set", "withdrawal.groups", "local.*")
	setDownstream(t, binary, site, fixture.address, "--tls-ca", fixture.ca)
	subscribeDownstream(t, binary, site)
	in, reader := dialIHAVEPeer(t, binary, site)
	defer in.Close()
	offerArticle(t, in, reader, target, ihaveArticle(target, "local.carried", time.Now(), "", "target body\r\n"), 235)
	select {
	case err := <-offered:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("downstream never saw the offer")
	}
	offerArticle(t, in, reader, cancellation,
		ihaveArticle(cancellation, "local.carried", time.Now(), "Control: cancel "+target+"\r\n", "withdraw\r\n"), 235)
	unblock()
	if event := fixture.receive(t); event.kind != "withdrawn-session-closed" {
		t.Fatalf("downstream received the withdrawn body: %+v", event)
	}
	if event := fixture.receive(t); event.kind != "article" || event.id != cancellation {
		t.Fatalf("cancel should be delivered normally: %+v", event)
	}
}
