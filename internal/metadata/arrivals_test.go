package metadata_test

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gonn/internal/metadata"
)

// arrivalsNow is the time the walks of these tests ask from.
var arrivalsNow = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

// fileArrival files an article that arrived at the time.
func fileArrival(t *testing.T, store *metadata.Store, id string, at time.Time, body *metadata.BodyMetadata) {
	t.Helper()
	entry := metadata.Article{History: metadata.History{MessageID: id, PostedAt: at, ArrivedAt: at}, Body: body}
	if err := store.Record(context.Background(), entry, "", nil); err != nil {
		t.Fatal(err)
	}
}

// walkArrivals walks all pages and returns the articles with their groups,
// and the number of pages.
func walkArrivals(t *testing.T, store *metadata.Store, since time.Time, limit int) (found []string, pages int) {
	t.Helper()
	before := int64(0)
	for {
		page, next, err := store.ArrivalsSince(context.Background(), since, before, limit)
		if err != nil {
			t.Fatal(err)
		}
		pages++
		if len(page) > limit {
			t.Fatalf("a page of %d articles, want at most %d", len(page), limit)
		}
		for _, arrival := range page {
			found = append(found, fmt.Sprint(arrival.MessageID, arrival.Groups))
		}
		if next == 0 {
			return found, pages
		}
		before = next
	}
}

func expectArrivals(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// The walk gives each article once, newest filing first, with the groups
// it is filed in, and passes over history without an article, whatever the
// size of the pages.
func TestArrivalsSince(t *testing.T) {
	store := openStore(t, filepath.Join(t.TempDir(), "metadata.sqlite"))
	if found, _ := walkArrivals(t, store, time.Unix(0, 0), 2); len(found) != 0 {
		t.Fatalf("an empty history has arrivals %q", found)
	}
	fileArrival(t, store, "<before>", arrivalsNow.Add(-time.Nanosecond), bodyFor(1000, "a"))
	fileArrival(t, store, "<at>", arrivalsNow, bodyFor(2000, "a"))
	crosspost := bodyFor(3000, "b", "a")
	crosspost.Newsgroups = append(crosspost.Newsgroups, "uncarried")
	fileArrival(t, store, "<crosspost>", arrivalsNow.Add(time.Second), crosspost)
	for i := range 5 {
		fileArrival(t, store, fmt.Sprintf("<rejected-%d>", i), arrivalsNow.Add(2*time.Second), nil)
	}
	fileArrival(t, store, "<last>", arrivalsNow.Add(3*time.Second), bodyFor(4000, "b"))
	for _, limit := range []int{1, 2, 3, 100} {
		found, _ := walkArrivals(t, store, arrivalsNow, limit)
		expectArrivals(t, found, "<last>[b]", "<crosspost>[b a]", "<at>[a]")
	}
	page, _, err := store.ArrivalsSince(t.Context(), arrivalsNow, 0, 1)
	if err != nil || len(page) != 1 || page[0].Token != bodyFor(4000, "b").Token {
		t.Fatalf("newest arrival %+v, %v, want the token of its filing", page, err)
	}
}

// History is only roughly in the order of arrival: an article that took
// long to file comes after ones that arrived later. The walk passes such
// an article, and stops soon after the time asked for.
func TestArrivalsSinceOutOfOrder(t *testing.T) {
	store := openStore(t, filepath.Join(t.TempDir(), "metadata.sqlite"))
	position := int64(0)
	file := func(id string, at time.Time) {
		t.Helper()
		position += 1000
		fileArrival(t, store, id, at, bodyFor(position, "a"))
	}
	for i := range 50 {
		file(fmt.Sprintf("<old-%d>", i), arrivalsNow.Add(-24*time.Hour+time.Duration(i)*time.Second))
	}
	file("<early>", arrivalsNow.Add(time.Second))
	// These arrived up to nine minutes before <early> and were filed later.
	for i := range 5 {
		file(fmt.Sprintf("<slow-%d>", i), arrivalsNow.Add(time.Duration(i-9)*time.Minute))
	}
	file("<late>", arrivalsNow.Add(time.Minute))
	found, pages := walkArrivals(t, store, arrivalsNow, 2)
	expectArrivals(t, found, "<late>[a]", "<early>[a]")
	// Seven recent rows and one page of old ones, not all fifty.
	if pages > 5 {
		t.Fatalf("the walk took %d pages of 2 rows", pages)
	}
}
