package admission

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"gonn/internal/article"
	"gonn/internal/articles"
	"gonn/internal/articles/articlestest"
	"gonn/internal/site"
	"gonn/internal/spool"
	"gonn/internal/storage"
)

// noDelivery stands in for outbound delivery with no peers: nothing is
// queued, and there are no queues to expire.
type noDelivery struct{}

func (noDelivery) Enqueue(context.Context, string, article.Parsed, spool.Token, time.Time) {}

func (noDelivery) ExpireQueues(context.Context, time.Time) (int64, error) { return 0, nil }

// The history of an article whose body is gone is forgotten with all of the
// week in which it arrived: once every article of the week is dated before the
// cutoff. An article can be dated a day after its arrival.
func TestExpiryForgetsWholeWeeksBeforeTheCutoff(t *testing.T) {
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
	db := articlestest.Open(t, dir, articles.Options{})
	settings := site.DefaultArticleSettings()
	// A Thursday, when a week since 1970 begins.
	week := time.Date(2026, time.November, 26, 0, 0, 0, 0, time.UTC)
	now := week.Add(24*time.Hour + settings.HistoryWindow)
	for id, arrived := range map[string]time.Time{
		"<kept@example.net>":      week,
		"<forgotten@example.net>": week.Add(-time.Second),
	} {
		token, err := rawBuffer.Store([]byte(id))
		if err != nil {
			t.Fatal(err)
		}
		entry := articles.Article{
			History: articles.History{MessageID: id, PostedAt: arrived, ArrivedAt: arrived},
			Body:    &articles.BodyMetadata{Token: token, Newsgroups: []string{"local.test"}, FiledGroups: []string{"local.test"}},
		}
		if err := db.Record(ctx, entry, nil); err != nil {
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
	if result, err := s.Expire(ctx, now.Add(-time.Nanosecond)); err != nil || result.Bodies != 2 || result.Weeks != 0 {
		t.Fatalf("expiry just before the cutoff: %+v, %v", result, err)
	}
	if result, err := s.Expire(ctx, now); err != nil || result.Weeks != 1 {
		t.Fatalf("expiry at the cutoff: %+v, %v", result, err)
	}
	if known, article := articlestest.Lookup(t, db, "<kept@example.net>"); !known || article != nil {
		t.Fatalf("in the week after it: known %v, article %+v; want history without a body", known, article)
	}
	if known, _ := articlestest.Lookup(t, db, "<forgotten@example.net>"); known {
		t.Fatal("history of the week before the cutoff is still known")
	}
}
