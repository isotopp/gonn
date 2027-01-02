package nntp

import (
	"context"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articles/articlestest"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/spool"
	"github.com/isotopp/gonn/internal/storage"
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
	history := articlestest.Open(t, dir, articles.Options{})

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
		entry := articles.Article{
			History: articles.History{MessageID: id, PostedAt: posted, ArrivedAt: now},
			Body:    &articles.BodyMetadata{Token: token, Newsgroups: []string{group}, FiledGroups: []string{group}},
		}
		if err := history.Record(ctx, entry, nil); err != nil {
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
		access:    NewAccess(Settings{}),
		readersOn: true,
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
		ctx: ctx, service: service, mode: readerMode,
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
	var expired []articles.BufferReference
	if err := history.VisitBufferReferences(ctx, buffer.ID(), func(ref articles.BufferReference) error {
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
	// A year later, the history of the week is forgotten. The other article
	// keeps its body and so its history.
	if weeks, err := history.PruneHistory(ctx, now.AddDate(1, 0, 0)); err != nil || weeks != 1 {
		t.Fatalf("prune history = %d weeks, %v", weeks, err)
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
