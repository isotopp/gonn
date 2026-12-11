package admission

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gonn/internal/article"
	"gonn/internal/metadata"
	"gonn/internal/site"
	"gonn/internal/spool"
	"gonn/internal/storage"
)

// noDelivery stands in for outbound delivery with no peers: nothing is
// queued, and there are no queues to expire.
type noDelivery struct{}

func (noDelivery) Enqueue(context.Context, string, article.Parsed, time.Time) {}

func (noDelivery) ExpireQueues(context.Context, time.Time) (int64, error) { return 0, nil }

func TestExpiryKeepsAbsentHistoryAtExactCutoff(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	path := filepath.Join(dir, "test.cycbuff")
	if err := spool.Create(path, 16<<10); err != nil {
		t.Fatal(err)
	}
	rawBuffer, err := spool.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer rawBuffer.Close()
	db, err := metadata.Open(ctx, filepath.Join(dir, "metadata.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, time.November, 29, 11, 14, 0, 123, time.UTC)
	settings := site.DefaultArticleSettings()
	cutoff := now.Add(-settings.HistoryWindow)
	for id, posted := range map[string]time.Time{
		"<exact@example.net>": cutoff,
		"<older@example.net>": cutoff.Add(-time.Nanosecond),
	} {
		token, err := rawBuffer.Store([]byte(id))
		if err != nil {
			t.Fatal(err)
		}
		entry := metadata.Article{
			History: metadata.History{MessageID: id, PostedAt: posted, ArrivedAt: now},
			Body:    &metadata.BodyMetadata{Token: token, Newsgroups: []string{"local.test"}, FiledGroups: []string{"local.test"}},
		}
		if err := db.File(ctx, entry, ""); err != nil {
			t.Fatal(err)
		}
	}
	s := New(Options{
		Articles: settings,
		History:  db,
		Storage: storage.Fixed(
			storage.Configuration{Buffers: []storage.BufferSettings{{Name: "test", Retired: true}}},
			map[string]*spool.Buffer{"test": rawBuffer}, db,
		),
		Delivery: noDelivery{},
	})
	if result, err := s.Expire(ctx, now); err != nil || result.Bodies != 2 || result.History != 1 {
		t.Fatalf("expiry at cutoff: %+v, %v", result, err)
	}
	atCutoff, err := db.Lookup(ctx, "<exact@example.net>")
	if err != nil || atCutoff.Body != nil {
		t.Fatalf("article at cutoff must retain history without its body: %+v, %v", atCutoff, err)
	}
	if _, err := db.Lookup(ctx, "<older@example.net>"); !errors.Is(err, metadata.ErrUnknown) {
		t.Fatalf("history older than cutoff returned %v", err)
	}
}
