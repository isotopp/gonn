package tests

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

	"gonn/internal/metadata"
	"gonn/internal/spool"

	"gonn/internal/site"
)

func TestCancelLocalWithdrawalAndOrdinaryRelay(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	siteDir := shortControlTestDir(t)
	initControlTestSite(t, binary, siteDir)
	legacyConfig, err := os.OpenFile(filepath.Join(siteDir, site.File), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := io.WriteString(legacyConfig, "\nwithdrawal:\n  groups: ''\n  pending-window: 1h\n")
	if err := errors.Join(writeErr, legacyConfig.Close()); err != nil {
		t.Fatal(err)
	}
	fixture := newDownstreamFixture(t, false, nil)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, siteDir))
	defer stop()
	configureIHAVEPeer(t, binary, siteDir)
	controlTestCommand(t, binary, siteDir, true, "operator", "group", "add", "local.carried")
	setDownstream(t, binary, siteDir, "127.0.0.1:1", "--tls-ca", fixture.ca)
	subscribeDownstream(t, binary, siteDir)

	in, reader := dialIHAVEPeer(t, binary, siteDir)
	defer in.Close()
	article := func(id, groups, extra string) {
		t.Helper()
		offerArticle(t, in, reader, id, ihaveArticle(id, groups, time.Now(), extra, "withdrawal fixture\r\n"), 235)
	}
	const late = "<late-cancel-target@example.net>"
	const early = "<early-cancel@example.net>"
	article(early, "local.carried", "Control: cancel "+late+"\r\n")
	in.Close()
	stop()
	defer startControlTestDaemon(t, binary, siteDir)()
	in, reader = dialIHAVEPeer(t, binary, siteDir)
	defer in.Close()
	article(late, "local.carried", "")

	const unlocked = "<unlocked@example.net>"
	const locked = "<locked@example.net>"
	keyText := base64.StdEncoding.EncodeToString([]byte("withdrawal test key"))
	valid := sha256.Sum256([]byte(keyText))
	different := sha512.Sum512([]byte("different encoded key text"))
	lock := "Cancel-Lock: future:abc sha512:" + base64.StdEncoding.EncodeToString(different[:]) +
		" (one matching lock is enough)\r\n sha256:" + base64.StdEncoding.EncodeToString(valid[:]) + "\r\n"

	article(unlocked, "local.carried,local.extra", "")
	article(locked, "local.carried,local.extra", lock)
	article("<cancel-unlocked@example.net>", "local.carried", "Control: cancel "+unlocked+"\r\n")
	article("<cancel-incorrect-key@example.net>", "local.carried,local.extra", "Control: cancel "+locked+"\r\nCancel-Key: sha256:d3Jvbmc=\r\n")

	article("<cancel-no-key@example.net>", "local.carried", "Control: cancel "+locked+"\r\n")

	db, err := metadata.Open(t.Context(), filepath.Join(siteDir, "storage", "metadata.sqlite"))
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
	setDownstream(t, binary, siteDir, fixture.address)
	want := []string{early, late, "<cancel-unlocked@example.net>", "<cancel-no-key@example.net>",
		"<cancel-incorrect-key@example.net>", "<cancel-locked@example.net>"}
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
	waitDownstreamQueueEmpty(t, siteDir)
}

func TestCancelBeforeDownstreamBodyRequestCompletes(t *testing.T) {
	t.Parallel()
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
	case <-time.After(daemonGuard()):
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
