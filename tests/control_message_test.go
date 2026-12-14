package tests

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gonn/internal/metadata"
	"gonn/internal/queue"
	"gonn/internal/spool"
)

func TestReviewGroupControlMessages(t *testing.T) {
	t.Parallel()
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := startControlTestDaemon(t, binary, site)
	t.Cleanup(func() {
		if stop != nil {
			stop()
		}
	})
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.admin")
	secret := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(secret, []byte("fixture-password\n"), 0600); err != nil {
		t.Fatal(err)
	}
	controlTestCommand(t, binary, site, true, "peer", "outbound", "set", "down", "127.0.0.1:1", "down-login", "--password-file", secret)
	runSubscriptionCLI(t, binary, site, true, "limit", "down", "local.admin")
	runSubscriptionCLI(t, binary, site, true, "request", "down", "local.admin")

	conn, reader := dialIHAVEPeer(t, binary, site)
	defer conn.Close()
	const create = "<Create.Group@example.net>"
	const ignore = "<Ignore.Group@example.net>"
	const remove = "<Remove.Group@example.net>"
	const noop = "<Noop.Group@example.net>"
	makeControl := func(id, command string) string {
		return ihaveArticle(id, "local.admin", time.Now(),
			"Approved: admin@example.net\r\nControl: "+command+"\r\n", "operator review\r\n")
	}
	creationArticle := makeControl(create, "newgroup local.review moderated")
	offerArticle(t, conn, reader, create, creationArticle, 235)
	offerArticle(t, conn, reader, ignore, makeControl(ignore, "newgroup local.ignored"), 235)
	if listed := controlTestCommand(t, binary, site, true, "operator", "group", "list"); listed != "local.admin\tunmoderated\n" {
		t.Fatalf("group catalogue changed before approval: %q", listed)
	}
	pending := func() string {
		return controlTestCommand(t, binary, site, true, "operator", "controlmsg", "list")
	}
	if listed := pending(); !strings.Contains(listed, create+"\tnewgroup local.review moderated") ||
		!strings.Contains(listed, ignore+"\tnewgroup local.ignored") {
		t.Fatalf("pending group proposals missing: %q", listed)
	}

	// Regular catalogue edits and reload preserve pending review.
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.temporary")
	controlTestCommand(t, binary, site, true, "operator", "group", "remove", "local.temporary")
	controlTestCommand(t, binary, site, true, "reload")
	sendNNTPCommand(t, conn, reader, "QUIT", 205)
	stop()
	stop = startControlTestDaemon(t, binary, site)
	if listed := pending(); !strings.Contains(listed, create) || !strings.Contains(listed, ignore) {
		t.Fatalf("pending proposals did not survive restart: %q", listed)
	}
	controlTestCommand(t, binary, site, true, "operator", "controlmsg", "approve", create)
	controlTestCommand(t, binary, site, true, "operator", "controlmsg", "ignore", ignore)
	if listed := pending(); listed != "pending: 0 of at most 10000\n" {
		t.Fatalf("reviewed proposals remain pending: %q", listed)
	}
	if listed := controlTestCommand(t, binary, site, true, "operator", "group", "list"); listed != "local.admin\tunmoderated\nlocal.review\tmoderated\n" {
		t.Fatalf("approval did not apply moderation or ignore changed the catalogue: %q", listed)
	}

	next, nextReader := dialIHAVEPeer(t, binary, site)
	defer next.Close()
	sendNNTPCommand(t, next, nextReader, "IHAVE "+ignore, 435)
	const beforeRemoval = "<Before.Remove@example.net>"
	ordinaryArticle := ihaveArticle(beforeRemoval, "local.review", time.Now(), "", "still retained\r\n")
	offerArticle(t, next, nextReader, beforeRemoval, ordinaryArticle, 235)
	offerArticle(t, next, nextReader, noop, makeControl(noop, "newgroup local.review moderated"), 235)
	offerArticle(t, next, nextReader, remove, makeControl(remove, "rmgroup local.review"), 235)
	if listed := pending(); listed != "pending: 1 of at most 10000\n"+remove+"\trmgroup local.review\n" {
		t.Fatalf("expected only the removal proposal: %q", listed)
	}
	controlTestCommand(t, binary, site, true, "operator", "controlmsg", "approve", remove)
	const afterRemoval = "<After.Remove@example.net>"
	offerArticle(t, next, nextReader, afterRemoval, ihaveArticle(afterRemoval, "local.review", time.Now(), "", "removed\r\n"), 437)
	if listed := controlTestCommand(t, binary, site, true, "operator", "group", "list"); listed != "local.admin\tunmoderated\n" {
		t.Fatalf("unexpected catalogue after removal: %q", listed)
	}

	sendNNTPCommand(t, next, nextReader, "QUIT", 205)
	stop()
	stop = nil

	peerQueue, err := queue.Open(t.Context(), filepath.Join(site, "peers", "down", "outbound.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer peerQueue.Close()
	entries, err := peerQueue.Newest(t.Context(), time.Now().Add(-time.Hour), 10)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, entry := range entries {
		ids = append(ids, entry.MessageID)
	}
	if want := []string{remove, noop, ignore, create}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("local review changed normal downstream selection: %v, want %v", ids, want)
	}

	history, err := metadata.Open(t.Context(), filepath.Join(site, "storage", "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer history.Close()
	buffer, err := spool.Open(filepath.Join(site, "storage", "default.cycbuff"))
	if err != nil {
		t.Fatal(err)
	}
	defer buffer.Close()
	for id, want := range map[string]string{create: creationArticle, beforeRemoval: ordinaryArticle} {
		token, err := history.Token(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		body, err := buffer.Read(token)
		if err != nil || string(body) != want {
			t.Fatalf("review changed retained article %s: %q, %v", id, body, err)
		}
	}
}
