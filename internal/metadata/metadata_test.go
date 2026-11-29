package metadata_test

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gonn/internal/metadata"
	"gonn/internal/spool"
)

func TestCrosspostMetadataSurvivesReopen(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "history #?.sqlite")
	store := openStore(t, path)
	groups := make([]string, 0, 41)
	for n := range 40 {
		groups = append(groups, fmt.Sprintf("local.original.group%02d", n))
	}
	groups = append(groups, "local.carried.last")
	filed := []string{groups[0], groups[len(groups)-1]}
	fullHeader := strings.Join(groups, ",")
	history := testHistory("<Exact.Case@example.net>")
	headers := metadata.Headers{
		From:       strings.Repeat("f", 513),
		Date:       strings.Repeat("d", 514),
		Subject:    strings.Repeat("s", 511) + "é and more",
		Newsgroups: fullHeader,
	}
	token := spool.Token{Position: 9, Length: 123}
	if _, err := rand.Read(token.BufferID[:]); err != nil {
		t.Fatal(err)
	}
	if err := store.File(ctx, metadata.Article{
		History: history,
		Body: &metadata.BodyMetadata{
			Token: token, Newsgroups: groups, FiledGroups: filed, Headers: headers,
		},
	}, "Wed, 02 Dec 2026 12:00:00 +0100"); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	store = openStore(t, path)
	defer store.Close()
	got, err := store.Lookup(ctx, history.MessageID)
	if err != nil {
		t.Fatal(err)
	}
	if got.MessageID != history.MessageID || !got.PostedAt.Equal(history.PostedAt) || !got.ArrivedAt.Equal(history.ArrivedAt) {
		t.Fatalf("lookup history = %+v, want %+v", got.History, history)
	}
	if got.Body == nil || got.Body.Token != token {
		t.Fatalf("lookup body = %+v, want token %+v", got.Body, token)
	}
	if !reflect.DeepEqual(got.Body.Newsgroups, groups) || !reflect.DeepEqual(got.Body.FiledGroups, filed) {
		t.Fatalf("lookup groups = %v, filed %v", got.Body.Newsgroups, got.Body.FiledGroups)
	}
	expires := time.Date(2026, time.December, 2, 11, 0, 0, 0, time.UTC)
	if got.Body.ExpiresAt == nil || !got.Body.ExpiresAt.Equal(expires) {
		t.Fatalf("lookup Expires = %v, want %v", got.Body.ExpiresAt, expires)
	}
	want := metadata.Headers{
		From:       strings.Repeat("f", 512),
		Date:       strings.Repeat("d", 512),
		Subject:    strings.Repeat("s", 511) + "\xc3",
		Newsgroups: fullHeader[:512],
	}
	if got.Body.Headers != want {
		t.Fatalf("header cache lengths = %d/%d/%d/%d, want four 512-byte prefixes",
			len(got.Body.Headers.From), len(got.Body.Headers.Date), len(got.Body.Headers.Subject), len(got.Body.Headers.Newsgroups))
	}
	if known, err := store.Known(ctx, "<exact.case@example.net>"); known || err != nil {
		t.Fatalf("lookup of case-variant ID = %v, %v; want unknown", known, err)
	}
}

func openStore(t *testing.T, path string) *metadata.Store {
	t.Helper()
	store, err := metadata.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func testHistory(id string) metadata.History {
	return metadata.History{
		MessageID: id,
		PostedAt:  time.Date(2026, time.November, 29, 12, 34, 56, 0, time.FixedZone("CET", 3600)),
		ArrivedAt: time.Date(2026, time.November, 29, 11, 35, 10, 91234, time.UTC),
	}
}

func TestHistorySurvivesSpoolOverwrite(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "default.cycbuff")
	if err := spool.Create(path, 3*4096+256); err != nil {
		t.Fatal(err)
	}
	buffer, err := spool.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer buffer.Close()

	article := []byte("Newsgroups: local.retained\r\n\r\noriginal")
	original, err := buffer.Store(article)
	if err != nil {
		t.Fatal(err)
	}
	store := openStore(t, filepath.Join(t.TempDir(), "history.sqlite"))
	defer store.Close()
	history := testHistory("<retained@example.net>")
	if err := store.File(ctx, metadata.Article{
		History: history,
		Body: &metadata.BodyMetadata{
			Token: original, Newsgroups: []string{"local.retained"}, FiledGroups: []string{"local.retained"},
		},
	}, ""); err != nil {
		t.Fatal(err)
	}
	token, err := store.Token(ctx, history.MessageID)
	if err != nil || token != original {
		t.Fatalf("Token = %+v, %v; want %+v", token, err, original)
	}
	if body, err := buffer.Read(token); err != nil || !bytes.Equal(body, article) {
		t.Fatalf("spool body = %q, %v; want %q", body, err, article)
	}
	for range 2 {
		if _, err := buffer.Store(bytes.Repeat([]byte{'x'}, 128)); err != nil {
			t.Fatal(err)
		}
	}
	if known, err := store.Known(ctx, history.MessageID); !known || err != nil {
		t.Fatalf("Known = %v, %v; want retained history", known, err)
	}
	if _, err := buffer.Read(token); !errors.Is(err, spool.ErrUnavailable) {
		t.Fatalf("reading the overwritten copy = %v; want unavailable", err)
	}
}

func TestHistoryOnlyDoesNotCreateABodyLocator(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "history.sqlite")
	store := openStore(t, path)
	history := testHistory("<trash@example.net>")
	if err := store.Remember(ctx, history); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store = openStore(t, path)
	defer store.Close()
	got, err := store.Lookup(ctx, history.MessageID)
	if err != nil || got.Body != nil || !got.PostedAt.Equal(history.PostedAt) || !got.ArrivedAt.Equal(history.ArrivedAt) {
		t.Fatalf("Lookup(%s) = %+v, %v; want history without a locator", history.MessageID, got, err)
	}
	if _, err := store.Token(ctx, history.MessageID); !errors.Is(err, spool.ErrUnavailable) {
		t.Fatalf("Token = %v; want unavailable", err)
	}
	if err := store.Remember(ctx, history); !errors.Is(err, metadata.ErrKnown) {
		t.Fatalf("duplicate Remember = %v; want known", err)
	}
}

func TestFailedFilingDoesNotReserveMessageID(t *testing.T) {
	ctx := t.Context()
	store := openStore(t, filepath.Join(t.TempDir(), "history.sqlite"))
	defer store.Close()
	history := testHistory("<retry@example.net>")
	article := metadata.Article{
		History: history,
		Body: &metadata.BodyMetadata{
			Newsgroups: []string{"local.retained"}, FiledGroups: []string{"local.retained"},
		},
	}
	if err := store.File(ctx, article, ""); err == nil {
		t.Fatal("File accepted a zero-length token")
	}
	if _, err := store.Lookup(ctx, history.MessageID); !errors.Is(err, metadata.ErrUnknown) {
		t.Fatalf("Lookup after failed File = %v; want absent history", err)
	}
	article.Body.Token.Length = 21
	if err := store.File(ctx, article, ""); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
}
