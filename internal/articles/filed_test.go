package articles_test

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/isotopp/gonn/internal/articles"
)

func filedAfter(t testing.TB, store *articles.Store, after int64, limit int) articles.FiledPage {
	t.Helper()
	page, err := store.FiledAfter(t.Context(), after, limit)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func oldestArticle(t testing.TB, store *articles.Store) int64 {
	t.Helper()
	oldest, err := store.OldestArticle(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return oldest
}

// The walk gives every article with a body in filing order, a page at a time, and
// passes over those that are rejected, withdrawn or cleared.
func TestFiledAfter(t *testing.T) {
	t.Parallel()
	store := openOn(t, newDisk(), articles.Options{})
	if page := filedAfter(t, store, 0, 10); len(page.Articles) != 0 || page.Through != 0 || page.Last != 0 {
		t.Fatalf("an empty store gives %+v", page)
	}
	if oldest := oldestArticle(t, store); oldest != 1 {
		t.Fatalf("the oldest article of an empty store is %d; want 1", oldest)
	}
	mustRecord(t, store, testArticle(1, "a", "b"))
	if err := store.Remember(t.Context(), testArticle(2).History); err != nil { // Rejected.
		t.Fatal(err)
	}
	mustRecord(t, store, testArticle(3, "b"))
	if err := store.Record(t.Context(), testArticle(4, "b"), func(f articles.Filing) error { return errors.New("refused") }); err == nil {
		t.Fatal("the filing was not refused")
	}
	// Article 5 gets the ID 5, since that of article 4 stays unused.
	if err := store.Record(t.Context(), testArticle(5, "b"), func(f articles.Filing) error { return f.Withdraw(messageID(3)) }); err != nil {
		t.Fatal(err)
	}
	if err := store.Remember(t.Context(), testArticle(6).History); err != nil {
		t.Fatal(err)
	}

	page := filedAfter(t, store, 0, 1)
	if len(page.Articles) != 1 || page.Through != 1 || page.Last != 6 {
		t.Fatalf("the first page is %+v", page)
	}
	first, want := page.Articles[0], testArticle(1)
	if first.HistoryID != 1 || first.MessageID != messageID(1) || first.Token != want.Body.Token || !first.ArrivedAt.Equal(want.ArrivedAt) ||
		!slices.Equal(first.Memberships, []articles.GroupMembership{{Group: "a", Number: 1}, {Group: "b", Number: 1}}) {
		t.Fatalf("the first article is %+v", first)
	}
	if page = filedAfter(t, store, 1, 1); len(page.Articles) != 0 || page.Through != 3 {
		t.Fatalf("the page with the withdrawn article is %+v", page)
	}
	if page = filedAfter(t, store, 3, 2); len(page.Articles) != 1 || page.Articles[0].HistoryID != 5 || page.Through != 6 {
		t.Fatalf("the last page is %+v", page)
	}
	if page = filedAfter(t, store, 6, 2); len(page.Articles) != 0 || page.Through != 6 || page.Last != 6 {
		t.Fatalf("after the last article: %+v", page)
	}
	if last, err := store.LastID(t.Context()); err != nil || last != 6 {
		t.Fatalf("the last ID is %d, %v; want 6", last, err)
	}

	// The oldest article follows what is cleared, also in a store that has none
	// left.
	for _, want := range []int64{1, 3, 5, 7} {
		if oldest := oldestArticle(t, store); oldest != want {
			t.Fatalf("the oldest article is %d; want %d", oldest, want)
		}
		if refs, err := store.BufferReferencesAfter(t.Context(), [16]byte{1}, 0, 100, 1); err != nil {
			t.Fatal(err)
		} else if _, err := store.ClearBodyReferences(t.Context(), refs); err != nil {
			t.Fatal(err)
		}
	}
	if page = filedAfter(t, store, 0, 10); len(page.Articles) != 0 || page.Through != 6 {
		t.Fatalf("without articles: %+v", page)
	}
	mustRecord(t, store, testArticle(7, "a"))
	if page = filedAfter(t, store, 0, 10); len(page.Articles) != 1 || page.Articles[0].HistoryID != 7 {
		t.Fatalf("after a new article: %+v", page)
	}
}

// Whoever follows the store while many connections file finds each article once,
// in rising order.
func TestFiledAfterMissesNothingWhileArticlesAreFiled(t *testing.T) {
	t.Parallel()
	store := openOn(t, newDisk(), articles.Options{})
	const connections, each = 8, 200
	var wait sync.WaitGroup
	for c := range connections {
		wait.Go(func() {
			for i := range each {
				if err := store.Record(t.Context(), testArticle(1+c*each+i, "a"), nil); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	defer wait.Wait()
	found := map[string]bool{}
	for after := int64(0); len(found) < connections*each; {
		if t.Failed() || t.Context().Err() != nil {
			return
		}
		page := filedAfter(t, store, after, 7)
		for _, article := range page.Articles {
			if article.HistoryID <= after || found[article.MessageID] {
				t.Fatalf("article %d came after %d", article.HistoryID, after)
			}
			after = article.HistoryID
			found[article.MessageID] = true
		}
		if after = page.Through; after == page.Last && after == connections*each && len(found) != connections*each {
			t.Fatalf("only %d of %d articles were found", len(found), connections*each)
		}
	}
}
