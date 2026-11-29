package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"

	"gonn/internal/metadata"
	"gonn/internal/queue"
	"gonn/internal/spool"
)

func TestAbruptRestartResumesIngestAndDelivery(t *testing.T) {
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	fixture := newDownstreamFixture(t, false, nil)
	dir := filepath.Join(site, "storage")
	bufferPath := filepath.Join(dir, "default.cycbuff")
	if err := os.Remove(bufferPath); err != nil {
		t.Fatal(err)
	}
	if err := spool.Create(bufferPath, 64<<10); err != nil {
		t.Fatal(err)
	}

	process, stopped := startControlTestProcess(t, binary, site)
	abruptStop := sync.OnceFunc(func() {
		t.Helper()
		if err := process.Kill(); err != nil {
			t.Errorf("kill daemon during intake: %v", err)
		}
		select {
		case err := <-stopped:
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				t.Errorf("daemon exit = %v; want SIGKILL", err)
				return
			}
			status, ok := exit.Sys().(syscall.WaitStatus)
			if !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
				t.Errorf("daemon exit = %v; want SIGKILL", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("killed daemon did not exit")
		}
	})
	t.Cleanup(abruptStop)
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.carried")
	controlTestCommand(t, binary, site, true, "operator", "config", "set", "withdrawal.groups", "local.carried")
	controlTestCommand(t, binary, site, true, "storage", "rule", "set", "history-only", "--groups", "local.trash", "--to", "trash")
	controlTestCommand(t, binary, site, true, "storage", "sync")
	setDownstream(t, binary, site, "127.0.0.1:1", "--tls-ca", fixture.ca)
	subscribeDownstream(t, binary, site)

	const survivor = "<survived-before-kill@example.net>"
	const lostTail = "<torn-tail-before-kill@example.net>"
	const historyOnly = "<history-only-before-kill@example.net>"
	const interrupted = "<interrupted-reception@example.net>"
	const withdrawal = "<pending-cancel-before-kill@example.net>"
	const target = "<cancel-target-after-kill@example.net>"
	const fresh = "<fresh-after-kill@example.net>"
	now := time.Now()
	in, reader := dialIHAVEPeer(t, binary, site)
	defer in.Close()
	transfer := func(id, groups, headers, body string) {
		t.Helper()
		offerArticle(t, in, reader, id, ihaveArticle(id, groups, now, headers, body+"\r\n"), 235)
	}
	transfer(survivor, "local.carried", "", "committed body")
	transfer(withdrawal, "local.carried", "Control: cancel "+target+"\r\n", "pending request")
	transfer(lostTail, "local.carried", "", "committed metadata with a torn tail fixture")
	transfer(historyOnly, "local.carried,local.trash", "", "retained in history only")

	dbPath := filepath.Join(dir, "metadata.sqlite")
	db, err := metadata.Open(t.Context(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	lostToken, err := db.Token(t.Context(), lostTail)
	if err != nil {
		t.Fatal(err)
	}
	pendingDeadline, err := db.NextWithdrawalDeadline(t.Context())
	if err != nil || pendingDeadline.IsZero() {
		t.Fatalf("missing pending deadline before crash: %v, %v", pendingDeadline, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	// Seed a previously queued ID that has since become history-only, in
	// addition to the three entries the live daemon accepted and queued.
	queuePath := filepath.Join(site, "peers", "down", "outbound.sqlite")
	outbox, err := queue.Open(t.Context(), queuePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := outbox.Enqueue(t.Context(), historyOnly, now, time.Time{}); err != nil {
		t.Fatal(err)
	}
	entries, err := outbox.Newest(t.Context(), time.Time{}, 10)
	if err != nil || len(entries) != 4 {
		t.Fatalf("offline pending work before crash: %v, %v", entries, err)
	}
	if err := outbox.Close(); err != nil {
		t.Fatal(err)
	}

	sendNNTPCommand(t, in, reader, "IHAVE "+interrupted, 335)
	if _, err := io.WriteString(in, ihaveArticle(interrupted, "local.carried", now, "", "partial article body\r\n")); err != nil {
		t.Fatal(err)
	}
	probe, probeReader := dialIHAVEPeer(t, binary, site)
	defer probe.Close()
	sendNNTPCommand(t, probe, probeReader, "CHECK "+interrupted, 431)
	abruptStop()
	in.Close()
	probe.Close()

	// Process kill reliably leaves recent writes in the OS cache. Damage the
	// last payload after the kill to model a torn body deterministically,
	// while leaving the history entry and queue record intact.
	damageRecoveryTail(t, bufferPath, lostToken)

	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	defer stop()
	db, err = metadata.Open(t.Context(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if reopened, err := db.NextWithdrawalDeadline(t.Context()); err != nil || !reopened.Equal(pendingDeadline) {
		t.Fatalf("pending deadline changed after abrupt restart: %v, %v; want %v", reopened, err, pendingDeadline)
	}

	in, reader = dialIHAVEPeer(t, binary, site)
	defer in.Close()
	sendNNTPCommand(t, in, reader, "IHAVE "+survivor, 435)
	sendNNTPCommand(t, in, reader, "IHAVE "+lostTail, 435)
	sendNNTPCommand(t, in, reader, "IHAVE "+historyOnly, 435)
	transfer(interrupted, "local.carried", "", "complete transmission retried")
	transfer(fresh, "local.carried", "", "first entirely new arrival")
	transfer(target, "local.carried", "", "target of pre-crash pending cancel")
	if _, err := db.Token(t.Context(), target); !errors.Is(err, spool.ErrUnavailable) {
		t.Fatalf("pre-crash pending cancel did not suppress the arriving target: %v", err)
	}

	setDownstream(t, binary, site, fixture.address)
	want := []string{survivor, withdrawal, interrupted, fresh}
	var got []string
	for range want {
		event := fixture.receive(t)
		if event.kind != "article" {
			t.Fatalf("unexpected downstream event after recovery: %+v", event)
		}
		got = append(got, event.id)
	}
	waitDownstreamQueueEmpty(t, site)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("delivery after abrupt restart = %v, want %v", got, want)
	}
	select {
	case extra := <-fixture.events:
		t.Fatalf("unexpected extra delivery after recovery: %+v", extra)
	default:
	}
}

func damageRecoveryTail(t *testing.T, path string, token spool.Token) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	// The fixture never wraps, so a logical position locates the record
	// directly. Keep its record header and cursor valid, and tear the body.
	const payloadStart = 3*4096 + 28
	if _, err := file.WriteAt(make([]byte, 12), payloadStart+token.Position+3); err != nil {
		t.Fatal(err)
	}
}
