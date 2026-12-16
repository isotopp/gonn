package nntp

import (
	"context"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gonn/internal/groups"
	"gonn/internal/metadata"
	"gonn/internal/reader"
	"gonn/internal/spool"
	"gonn/internal/storage"
)

func TestOverviewSkipsAnExpiredIndexEntryAfterMessageIDIsFiledElsewhere(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	dir := t.TempDir()
	path := filepath.Join(dir, "overview.cycbuff")
	if err := spool.Create(path, 32<<10); err != nil {
		t.Fatal(err)
	}
	buffer, err := spool.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer buffer.Close()
	history, err := metadata.Open(ctx, filepath.Join(dir, "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer history.Close()

	now := time.Now().UTC().Truncate(time.Second)
	const visible = "local.visible"
	const hidden = "local.hidden"
	const first = "<visible-first@example.net>"
	const reused = "<later-refiled@example.net>"
	file := func(id, group, subject string, posted time.Time) {
		t.Helper()
		raw := ihaveArticle(id, group, posted, "", "overview fixture\r\n")
		raw = strings.Replace(raw, "Subject: Fixture", "Subject: "+subject, 1)
		token, err := buffer.Store([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		entry := metadata.Article{
			History: metadata.History{MessageID: id, PostedAt: posted, ArrivedAt: now},
			Body:    &metadata.BodyMetadata{Token: token, Newsgroups: []string{group}, FiledGroups: []string{group}},
		}
		if err := history.File(ctx, entry, ""); err != nil {
			t.Fatal(err)
		}
	}
	file(first, visible, "first visible article", now)
	file(reused, visible, "old visible subject", now.Add(-time.Hour))

	catalogue, err := groups.NewCatalogue([]groups.Group{{Name: visible}, {Name: hidden}})
	if err != nil {
		t.Fatal(err)
	}
	const username = "overview-reader"
	const secret = "authenticated-fixture"
	accounts, err := reader.Accounts{}.Change(dir, "user.add", []string{username, visible, secret})
	if err != nil {
		t.Fatal(err)
	}
	service := &Service{
		role:   ReaderRole,
		access: NewAccess(Settings{ReaderEnabled: true}),
		readers: reader.New(reader.Options{
			Articles: history,
			Storage:  storage.Fixed(storage.Configuration{}, map[string]*spool.Buffer{"default": buffer}, history),
		}, reader.Settings{Accounts: accounts, Catalogue: catalogue}),
	}
	identity, ok := service.loginReader(username, secret)
	if !ok {
		t.Fatal("login refused")
	}
	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		if err := clientConn.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}
	}
	session := &nntpSession{
		ctx: ctx, service: service,
		conn: serverConn, encrypted: true, readerGroup: visible,
		readerIdentity: identity,
	}
	done := make(chan error, 1)
	go func() {
		defer serverConn.Close()
		_, err := session.command("OVER", "1-2")
		done <- err
	}()

	// OVER has loaded both numbered entries when it writes the first 224
	// response. Leave that write blocked on the pipe before it looks up #2.
	var prefix [1]byte
	if _, err := io.ReadFull(clientConn, prefix[:]); err != nil {
		t.Fatal(err)
	}
	var expired []metadata.BufferReference
	if err := history.VisitBufferReferences(ctx, buffer.ID(), func(ref metadata.BufferReference) error {
		if ref.MessageID == reused {
			expired = append(expired, ref)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if removed, err := history.ClearBodyReferences(ctx, expired); err != nil || removed != 1 {
		t.Fatalf("clear old visible reference = %d, %v", removed, err)
	}
	if removed, err := history.PruneAbsentHistory(ctx, now, 10); err != nil || removed != 1 {
		t.Fatalf("prune old visible history = %d, %v", removed, err)
	}
	file(reused, hidden, "new private subject", now)

	rest, err := io.ReadAll(clientConn)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	response := string(prefix[:]) + string(rest)
	rows := strings.Split(response, "\r\n")
	if len(rows) != 4 || !strings.HasPrefix(rows[0], "224 ") ||
		!strings.HasPrefix(rows[1], "1\tfirst visible article\t") || rows[2] != "." {
		t.Fatalf("OVER returned an unexpected article after expiry and refiling: %q", response)
	}
}

// ihaveArticle is the article fixture of the daemon's IHAVE tests.
func ihaveArticle(id, groups string, date time.Time, extra, body string) string {
	return "Message-ID: " + id + "\r\n" +
		"Newsgroups: " + groups + "\r\n" +
		"Date: " + date.Format(time.RFC1123Z) + "\r\n" +
		"From: Poster <poster@example.net>\r\n" +
		"Path: source.example!!other.example!.POSTED!not-for-mail\r\n" +
		"Subject: Fixture\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n" +
		extra + "\r\n" + body
}
