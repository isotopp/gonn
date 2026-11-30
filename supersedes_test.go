package main

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"gonn/internal/groups"
	"gonn/internal/metadata"
	"gonn/internal/queue"
	"gonn/internal/spool"
)

func TestSupersedesWireAdmissionAndRelease(t *testing.T) {
	binary := buildControlTestBinary(t)
	site := shortControlTestDir(t)
	initControlTestSite(t, binary, site)
	stop := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	defer stop()
	configureIHAVEPeer(t, binary, site)
	controlTestCommand(t, binary, site, true, "operator", "group", "add", "local.carried")
	controlTestCommand(t, binary, site, true, "operator", "config", "set", "withdrawal.groups", "local.carried")
	setDownstream(t, binary, site, "127.0.0.1:1")
	subscribeDownstream(t, binary, site)
	now := time.Now()
	in, reader := dialIHAVEPeer(t, binary, site)
	defer in.Close()

	const unknownIHAVE = "<future-ihave-original@example.net>"
	const unknownStream = "<future-stream-original@example.net>"
	const heldIHAVE = "<pending-ihave-supersede@example.net>"
	const heldStream = "<pending-stream-supersede@example.net>"
	rawIHAVE := ihaveArticle(heldIHAVE, "local.carried", now, "Supersedes: "+unknownIHAVE+"\r\n", ".replacement bytes\r\n")
	rawStream := ihaveArticle(heldStream, "local.carried", now, "Supersedes: "+unknownStream+"\r\n", "another replacement\r\n")
	offerArticle(t, in, reader, heldIHAVE, rawIHAVE, 235)
	writeStreamingTestCommands(t, in, streamingTestArticle(heldStream, rawStream))
	expectStreamingResponse(t, reader, 239, heldStream)
	sendNNTPCommand(t, in, reader, "IHAVE "+heldIHAVE, 435)
	sendNNTPCommand(t, in, reader, "IHAVE "+heldStream, 435)

	dir := filepath.Join(site, "storage")
	db, err := metadata.Open(t.Context(), filepath.Join(dir, "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	checkHeld := func(id string) {
		t.Helper()
		if _, err := db.Lookup(t.Context(), id); !errors.Is(err, metadata.ErrUnknown) {
			t.Fatalf("held replacement %s was visible to readers: %v", id, err)
		}
		if _, err := db.Token(t.Context(), id); !errors.Is(err, spool.ErrUnavailable) {
			t.Fatalf("held replacement %s has a relay locator: %v", id, err)
		}
	}
	checkHeld(heldIHAVE)
	checkHeld(heldStream)
	if indexed, err := db.GroupArticles(t.Context(), "local.carried", 1, 10, 10); err != nil || len(indexed) != 0 {
		t.Fatalf("held replacements received group numbers: %v, %v", indexed, err)
	}
	outbox, err := queue.Open(t.Context(), filepath.Join(site, "peers", "down", "outbound.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer outbox.Close()
	if entries, err := outbox.Newest(t.Context(), time.Time{}, 10); err != nil || len(entries) != 0 {
		t.Fatalf("held replacements were enqueued: %v, %v", entries, err)
	}

	offerArticle(t, in, reader, unknownIHAVE, ihaveArticle(unknownIHAVE, "local.carried", now, "", "target arrives\r\n"), 235)
	if _, err := db.Token(t.Context(), heldIHAVE); err != nil {
		t.Fatalf("eligible pending replacement did not become available: %v", err)
	}
	if _, err := db.Token(t.Context(), unknownIHAVE); !errors.Is(err, spool.ErrUnavailable) {
		t.Fatalf("target arriving for an eligible replacement was available: %v", err)
	}
	if entries, err := outbox.Newest(t.Context(), time.Time{}, 10); err != nil || len(entries) != 1 || entries[0].MessageID != heldIHAVE {
		t.Fatalf("unexpected entries after pending resolution: %v, %v", entries, err)
	}
	if indexed, err := db.GroupArticles(t.Context(), "local.carried", 1, 10, 10); err != nil ||
		len(indexed) != 1 || indexed[0] != (metadata.GroupArticle{Number: 2, MessageID: heldIHAVE}) {
		t.Fatalf("group index after promoted replacement = %v, %v, want only replacement at number 2", indexed, err)
	}
	checkHeld(heldStream)

	const locked = "<locked-original@example.net>"
	const wrong = "<invalid-key-replacement@example.net>"
	const right = "<valid-key-replacement@example.net>"
	const denied = "<denied-replacement@example.net>"
	encodedKey := base64.StdEncoding.EncodeToString([]byte("replacement test key"))
	lockHash := sha256.Sum256([]byte(encodedKey))
	lockHeader := "Cancel-Lock: sha256:" + base64.StdEncoding.EncodeToString(lockHash[:]) + "\r\n"
	offerArticle(t, in, reader, locked, ihaveArticle(locked, "local.carried,local.extra", now, lockHeader, "locked body\r\n"), 235)
	writeStreamingTestCommands(t, in, streamingTestArticle(wrong,
		ihaveArticle(wrong, "local.carried,local.extra", now, "Supersedes: "+locked+"\r\nCancel-Key: sha256:d3Jvbmc=\r\n", "bad replacement\r\n")))
	expectStreamingResponse(t, reader, 439, wrong)
	if _, err := db.Token(t.Context(), locked); err != nil {
		t.Fatalf("bad key withdrew original: %v", err)
	}
	if _, err := db.Lookup(t.Context(), wrong); !errors.Is(err, metadata.ErrUnknown) {
		t.Fatalf("rejected replacement left accepted history: %v", err)
	}
	controlTestCommand(t, binary, site, true, "operator", "config", "set", "withdrawal.groups", "")
	offerArticle(t, in, reader, denied, ihaveArticle(denied, "local.carried", now,
		"Supersedes: "+locked+"\r\nCancel-Key: sha256:"+encodedKey+"\r\n", "policy denied\r\n"), 437)
	if _, err := db.Token(t.Context(), locked); err != nil {
		t.Fatalf("policy denial withdrew original: %v", err)
	}
	controlTestCommand(t, binary, site, true, "operator", "config", "set", "withdrawal.groups", "local.carried")
	offerArticle(t, in, reader, "<malformed-replacement@example.net>",
		"Supersedes: "+locked+"\r\nCancel-Key: sha256:"+encodedKey+"\r\n\r\ninvalid article\r\n", 437)
	if _, err := db.Token(t.Context(), locked); err != nil {
		t.Fatalf("malformed replacement withdrew original: %v", err)
	}
	offerArticle(t, in, reader, right, ihaveArticle(right, "local.carried", now,
		"Supersedes: "+locked+"\r\nCancel-Key: sha256:"+encodedKey+"\r\n", "authorized replacement\r\n"), 235)
	if _, err := db.Token(t.Context(), locked); !errors.Is(err, spool.ErrUnavailable) {
		t.Fatalf("valid key failed to withdraw original: %v", err)
	}

	const replacesExpired = "<replacement-for-expired@example.net>"
	offerArticle(t, in, reader, replacesExpired, ihaveArticle(replacesExpired, "local.carried", now,
		"Supersedes: "+locked+"\r\n", "target is known expired\r\n"), 235)
	if _, err := db.Token(t.Context(), replacesExpired); err != nil {
		t.Fatalf("known-expired replacement was not accepted: %v", err)
	}
	in.Close()
	stop()

	buffer, err := spool.Open(filepath.Join(dir, "default.cycbuff"))
	if err != nil {
		t.Fatal(err)
	}
	token, err := db.Token(t.Context(), heldIHAVE)
	if err != nil {
		_ = buffer.Close()
		t.Fatal(err)
	}
	raw, err := buffer.Read(token)
	if closeErr := buffer.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err != nil || string(raw) != rawIHAVE {
		t.Fatalf("released replacement bytes = %q, %v; want exactly %q", raw, err, rawIHAVE)
	}

	// Simulate an interruption after the authorization transaction but
	// before this ready body could be filed or enqueued.
	const recoveryID = "<ready-on-daemon-restart@example.net>"
	recoveryRaw := ihaveArticle(recoveryID, "local.carried", now, "Supersedes: "+locked+"\r\n", "recovered ready bytes\r\n")
	if err := db.WithFiling(t.Context(), func(f *metadata.Filing) error {
		request := metadata.PendingWithdrawal{RequestID: recoveryID, TargetID: locked,
			Groups: []string{"local.carried"}, Deadline: now.Add(time.Hour)}
		if err := f.HoldReplacement(request, metadata.HeldReplacement{RequestID: recoveryID,
			Source: "upstream", ArrivedAt: now, FiledGroups: []string{"local.carried"}, Destination: "default", Raw: []byte(recoveryRaw)}); err != nil {
			return err
		}
		return f.ReadyReplacement(recoveryID)
	}); err != nil {
		t.Fatal(err)
	}
	restarted := sync.OnceFunc(startControlTestDaemon(t, binary, site))
	defer restarted()
	for deadline := time.Now().Add(5 * time.Second); ; {
		entries, err := outbox.Newest(t.Context(), time.Time{}, 10)
		if err != nil {
			t.Fatal(err)
		}
		queued := false
		for _, entry := range entries {
			queued = queued || entry.MessageID == recoveryID
		}
		if queued {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("ready replacement was not enqueued after daemon restart")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := db.Token(t.Context(), recoveryID); err != nil {
		t.Fatalf("ready replacement did not become available after restart: %v", err)
	}
}

func TestSupersedesForForgottenTargetExpiresAtOriginalDeadline(t *testing.T) {
	ctx := t.Context()
	site := t.TempDir()
	storageDir := filepath.Join(site, "storage")
	if err := os.Mkdir(storageDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := spool.Create(filepath.Join(storageDir, "default.cycbuff"), 64<<10); err != nil {
		t.Fatal(err)
	}
	storage, err := openStorage(site, storageDir)
	if err != nil {
		t.Fatal(err)
	}
	defer storage.close()
	catalogue, err := groups.NewCatalogue([]groups.Group{{Name: "local.carried"}})
	if err != nil {
		t.Fatal(err)
	}
	s := &controlServer{site: site, cfg: defaultSite(), storage: storage, groups: catalogue}
	s.cfg.Withdrawal.Groups = "*"
	clock := time.Date(2026, 11, 29, 3, 14, 0, 0, time.UTC)
	start := clock
	open := func() *articleAdmission {
		t.Helper()
		a, err := openArticleAdmission(ctx, s)
		if err != nil {
			t.Fatal(err)
		}
		a.now = func() time.Time { return clock }
		s.admission = a
		return a
	}
	a := open()

	const forgotten = "<forgotten-target@example.net>"
	const replacement = "<expires-before-target@example.net>"
	oldPost := start.Add(-91 * 24 * time.Hour)
	if err := a.history.Remember(ctx, metadata.History{MessageID: forgotten, ArrivedAt: oldPost, PostedAt: oldPost}); err != nil {
		t.Fatal(err)
	}
	if removed, err := a.history.PruneAbsentHistory(ctx, start.Add(-90*24*time.Hour), 1); err != nil || removed != 1 {
		t.Fatalf("forget target history: %d, %v", removed, err)
	}
	raw := ihaveArticle(replacement, "local.carried", start, "Supersedes: "+forgotten+"\r\n", "pending replacement\r\n")
	file := func(id, raw string) {
		t.Helper()
		if result, err := a.file(ctx, "upstream", id, []byte(raw)); result != transferAccepted || err != nil {
			t.Fatalf("file %s = %v, %v; expected normal success", id, result, err)
		}
	}
	file(replacement, raw)
	if _, err := a.history.Token(ctx, replacement); !errors.Is(err, spool.ErrUnavailable) {
		t.Fatalf("forgotten target was treated as known expired: %v", err)
	}
	if err := a.close(); err != nil {
		t.Fatal(err)
	}

	s.cfg.Withdrawal.PendingWindow = 5 * time.Minute
	a = open()
	defer a.close()
	clock = start.Add(30 * time.Minute)
	if deadline, err := a.nextWithdrawalDeadline(ctx, clock); err != nil || !deadline.Equal(start.Add(time.Hour)) {
		t.Fatalf("deadline after restart = %v, %v; want original deadline", deadline, err)
	}
	if offered, _ := a.offer(ctx, replacement, false); offered != transferRefused {
		t.Fatal("pending replacement did not suppress a duplicate offer")
	}

	// Simulate recovery after a target transaction completed authorization
	// but before the replacement reached the cycbuff.
	const ready = "<ready-before-interruption@example.net>"
	readyReceivedAt := clock
	readyRaw := ihaveArticle(ready, "local.carried", readyReceivedAt, "Supersedes: <resolved@example.net>\r\n", "ready bytes\r\n")
	if err := a.history.WithFiling(ctx, func(f *metadata.Filing) error {
		request := metadata.PendingWithdrawal{RequestID: ready, TargetID: "<resolved@example.net>",
			Groups: []string{"local.carried"}, Deadline: clock.Add(time.Minute)}
		if err := f.HoldReplacement(request, metadata.HeldReplacement{RequestID: ready, Source: "upstream",
			ArrivedAt: clock, FiledGroups: []string{"local.carried"}, Destination: "default", Raw: []byte(readyRaw)}); err != nil {
			return err
		}
		return f.ReadyReplacement(ready)
	}); err != nil {
		t.Fatal(err)
	}
	if offered, _ := a.offer(ctx, ready, false); offered != transferRefused {
		t.Fatal("ready replacement did not suppress a duplicate offer")
	}
	clock = start.Add(time.Hour)
	file(forgotten, ihaveArticle(forgotten, "local.carried", clock, "", "too late for replacement\r\n"))
	if _, err := a.history.Token(ctx, forgotten); err != nil {
		t.Fatalf("expired request withdrew a late original: %v", err)
	}
	if _, err := a.history.Token(ctx, replacement); !errors.Is(err, spool.ErrUnavailable) {
		t.Fatalf("expired replacement became available after target arrival: %v", err)
	}
	if deadline, err := a.nextWithdrawalDeadline(ctx, clock); err != nil || !deadline.IsZero() {
		t.Fatalf("expired requests remained: %v, %v", deadline, err)
	}
	if offered, _ := a.offer(ctx, replacement, false); offered != transferWanted {
		t.Fatal("expired replacement still reserved its Message-ID")
	}
	if err := a.promoteReadyReplacements(ctx); err != nil {
		t.Fatal(err)
	}
	token, err := a.history.Token(ctx, ready)
	if err != nil {
		t.Fatal(err)
	}
	if raw, err := storage.active.buffers["default"].Read(token); err != nil || string(raw) != readyRaw {
		t.Fatalf("ready recovery lost replacement bytes: %q, %v", raw, err)
	}
	recovered, err := a.history.Lookup(ctx, ready)
	if err != nil || !recovered.ArrivedAt.Equal(readyReceivedAt) || !recovered.PostedAt.Equal(readyReceivedAt) {
		t.Fatalf("promotion changed the original receipt or posting time: %+v, %v", recovered, err)
	}
	indexed, err := a.history.GroupArticles(ctx, "local.carried", 1, 10, 10)
	if err != nil || len(indexed) != 2 || indexed[0] != (metadata.GroupArticle{Number: 1, MessageID: forgotten}) ||
		indexed[1] != (metadata.GroupArticle{Number: 2, MessageID: ready}) {
		t.Fatalf("ready replacement should receive its number after the original filing: %v, %v", indexed, err)
	}

}
