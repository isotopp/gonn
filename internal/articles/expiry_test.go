package articles_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/spool"
)

const (
	day  = 24 * time.Hour
	week = 7 * day
)

// thursday is the begin of a week, as weeks are counted from 1970.
var thursday = time.Date(2026, 9, 3, 0, 0, 0, 0, time.UTC)

func mustPrune(t testing.TB, store *articles.Store, cutoff time.Time) {
	t.Helper()
	if _, err := store.PruneHistory(t.Context(), cutoff); err != nil {
		t.Fatal(err)
	}
}

func wantKnown(t testing.TB, store *articles.Store, messageID string, want bool) {
	t.Helper()
	if known, err := store.Known(t.Context(), messageID); err != nil || known != want {
		t.Errorf("Known %s = %v, %v; want %v", messageID, known, err, want)
	}
}

// references returns all references to the buffer of testArticle.
func references(t testing.TB, store *articles.Store) []articles.BufferReference {
	t.Helper()
	found, err := store.BufferReferencesAfter(t.Context(), [16]byte{1}, 0, math.MaxInt64, math.MaxInt)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func mustClear(t testing.TB, store *articles.Store, entries []articles.BufferReference) {
	t.Helper()
	if n, err := store.ClearBodyReferences(t.Context(), entries); err != nil || n != int64(len(entries)) {
		t.Fatalf("cleared %d of %d references, %v", n, len(entries), err)
	}
}

// US-04: an ID is known for the window after its arrival, also if it is dated
// a day ahead, and forgotten eight days later at most. Expiry runs daily.
func TestHistoryWindow(t *testing.T) {
	t.Parallel()
	for _, window := range []time.Duration{30 * day, 90 * day, 52 * week} {
		t.Run(fmt.Sprint(window), func(t *testing.T) {
			t.Parallel()
			store := openOn(t, newDisk(), articles.Options{CacheSize: 1 << 20, MemTableSize: 1 << 20})
			type sent struct {
				id              string
				posted, arrived time.Time
			}
			var all []sent
			firstKnown := 0 // Earlier ones are forgotten.
			for now := thursday; now.Before(thursday.Add(window + 30*day)); now = now.Add(day) {
				for _, arrived := range []time.Time{now.Add(1), now.Add(day - 1)} {
					for _, posted := range []time.Time{arrived, arrived.Add(day)} {
						article := articles.History{MessageID: messageID(len(all)), PostedAt: posted, ArrivedAt: arrived}
						if err := store.Remember(t.Context(), article); err != nil {
							t.Fatal(err)
						}
						all = append(all, sent{article.MessageID, posted, arrived})
					}
				}
				expiry := now.Add(day)
				cutoff := expiry.Add(-window)
				mustPrune(t, store, cutoff)
				// IDs are forgotten in the order of their arrival.
				for ; ; firstKnown++ {
					known, err := store.Known(t.Context(), all[firstKnown].id)
					if err != nil {
						t.Fatal(err)
					}
					if known {
						break
					}
					if s := all[firstKnown]; !s.posted.Before(cutoff) || !s.arrived.Before(cutoff) {
						t.Fatalf("%v: an article of %v, arrived %v, is forgotten", expiry, s.posted, s.arrived)
					}
				}
				if s := all[firstKnown]; expiry.Sub(s.arrived) > window+8*day {
					t.Fatalf("%v: an article that arrived %v is still known", expiry, s.arrived)
				}
			}
			if firstKnown == 0 {
				t.Error("nothing was forgotten")
			}
			if _, history := checkRules(t, store); history != len(all)-firstKnown {
				t.Errorf("%d entries in history, want %d", history, len(all)-firstKnown)
			}
		})
	}
}

// US-04: an article with a retained body stays in every answer, however old it
// is. It is forgotten by the expiry after its body is cleared.
func TestRetainedBodyOutlivesItsWeek(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), articles.Dirname)
	store := openStore(t, path, articles.Options{})
	const filed = 1000 // More than a page.
	for n := range filed {
		article := testArticle(n, "a")
		if n%2 == 1 {
			article.Body = nil
		}
		mustRecord(t, store, article)
	}
	withdrawn := messageID(20)
	if err := store.Record(t.Context(), testArticle(filed, "a"), func(f articles.Filing) error { return f.Withdraw(withdrawn) }); err != nil {
		t.Fatal(err)
	}
	later := start.Add(10 * week)
	if weeks, err := store.PruneHistory(t.Context(), later); err != nil || weeks != 1 {
		t.Errorf("forgot %d weeks, %v; want 1", weeks, err)
	}
	if weeks, err := store.PruneHistory(t.Context(), later); err != nil || weeks != 0 {
		t.Errorf("forgot %d weeks again, %v", weeks, err)
	}
	for range 2 {
		for _, n := range []int{0, 2, 998} {
			wantKnown(t, store, messageID(n), true)
			want := spool.Token{BufferID: [16]byte{1}, Position: int64(n), Length: 100}
			if article, err := store.IndexedArticle(t.Context(), messageID(n)); err != nil || article.Token != want || len(article.Memberships) != 1 {
				t.Errorf("IndexedArticle of %d = %+v, %v", n, article, err)
			}
			copied := testArticle(n, "a")
			if err := store.Record(t.Context(), copied, nil); !errors.Is(err, articles.ErrKnown) {
				t.Errorf("a copy of article %d: %v", n, err)
			}
		}
		for _, n := range []int{1, 3, 999} {
			wantKnown(t, store, messageID(n), false)
		}
		wantKnown(t, store, withdrawn, true)
		if bodies, history := checkRules(t, store); bodies != filed/2+1 || history != bodies {
			t.Errorf("%d entries in history for %d bodies", history, bodies)
		}
		if err := store.Close(context.Background()); err != nil {
			t.Fatal(err)
		}
		store = openStore(t, path, articles.Options{})
	}

	mustClear(t, store, references(t, store))
	wantKnown(t, store, messageID(0), true)
	checkRules(t, store)
	mustPrune(t, store, start.Add(-week)) // The window has become longer.
	wantKnown(t, store, messageID(0), true)
	mustPrune(t, store, later)
	if bodies, history := checkRules(t, store); bodies != 0 || history != 0 {
		t.Errorf("%d bodies and %d entries in history after all has expired", bodies, history)
	}
}

// A spool that keeps articles for longer than the window holds on to its
// history, but to no more than that.
func TestHistoryOfALargeSpoolIsBounded(t *testing.T) {
	t.Parallel()
	store := openOn(t, newDisk(), articles.Options{})
	const window, retained, daily = 2 * week, 5 * week / day, 20
	for today := range 100 {
		now := thursday.Add(time.Duration(today) * day)
		for n := range daily {
			article := testArticle(today*daily+n, "a")
			article.ArrivedAt, article.PostedAt = now, now
			mustRecord(t, store, article)
		}
		if all := references(t, store); len(all) > int(retained)*daily {
			mustClear(t, store, all[:len(all)-int(retained)*daily])
		}
		mustPrune(t, store, now.Add(-window))
		if bodies, history := checkRules(t, store); history != bodies {
			t.Fatalf("day %d: %d entries in history for %d bodies", today, history, bodies)
		}
	}
}

// Expiry runs while articles arrive, also in the week that it forgets, while
// bodies are cleared, and while readers ask for what is retained.
func TestExpiryWhileFiling(t *testing.T) {
	t.Parallel()
	store := openOn(t, newDisk(), articles.Options{MemTableSize: 256 << 10})
	const filings, rounds = 600, 3
	for round := range rounds {
		at := func(n int) articles.Article {
			article := testArticle(round*10_000+n, "a")
			article.PostedAt = thursday.Add(time.Duration(round) * week)
			article.ArrivedAt = article.PostedAt
			return article
		}
		for n := range filings {
			mustRecord(t, store, at(n))
		}
		old := references(t, store)
		retained, cleared := old[:0:0], old[:0:0]
		for i, entry := range old {
			if i%2 == 0 {
				retained = append(retained, entry)
			} else {
				cleared = append(cleared, entry)
			}
		}
		stop := make(chan struct{})
		var writing, reading sync.WaitGroup
		for reader := range 4 {
			reading.Go(func() {
				for i := reader; ; i += 7 {
					select {
					case <-stop:
						return
					default:
					}
					wantKnown(t, store, retained[i%len(retained)].MessageID, true)
				}
			})
		}
		var late atomic.Int64
		for filer := range 4 {
			writing.Go(func() {
				for n := filings + filer; n < 2*filings; n += 4 {
					article := at(n)
					if err := store.Record(t.Context(), article, nil); err != nil {
						t.Error(err)
					}
					wantKnown(t, store, article.MessageID, true)
					late.Add(1)
				}
			})
		}
		writing.Go(func() {
			for len(cleared) > 0 {
				n := min(7, len(cleared))
				mustClear(t, store, cleared[:n])
				cleared = cleared[n:]
			}
		})
		writing.Go(func() {
			for late.Load() < filings {
				mustPrune(t, store, thursday.Add(time.Duration(round+3)*week))
			}
		})
		writing.Wait()
		close(stop)
		reading.Wait()
		bodies, history := checkRules(t, store)
		mustPrune(t, store, thursday.Add(time.Duration(round+3)*week))
		if bodies, history := checkRules(t, store); history != bodies {
			t.Errorf("round %d: %d entries in history for %d bodies", round, history, bodies)
		}
		if want := len(retained) + filings; bodies != want {
			t.Errorf("round %d: %d bodies and %d entries in history, want %d", round, bodies, history, want)
		}
	}
}

// Expiry must go on when filing has stopped because little space is left,
// since it can free some. While writes are held it returns with an error.
func TestExpiryOnAFullDisk(t *testing.T) {
	t.Parallel()
	disk := newDisk()
	store := openOn(t, disk, articles.Options{})
	for n := range 3 {
		mustRecord(t, store, testArticle(n, "a"))
	}
	owner := articles.PostOwnership{AccountID: "reader", ExpiresAt: start.Add(time.Hour)}
	if err := store.Record(t.Context(), testArticle(3, "a"), func(f articles.Filing) error {
		return f.RecordOwner(testArticle(3).History, owner)
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetMetabufTurn(t.Context(), "ring", articles.MetabufTurn{Member: "m", End: 1}); err != nil {
		t.Fatal(err)
	}
	later, all := start.Add(10*week), references(t, store)
	expiry := []struct {
		name string
		run  func(ctx context.Context) error
	}{
		{"SetMetabufTurn", func(ctx context.Context) error {
			return store.SetMetabufTurn(ctx, "ring", articles.MetabufTurn{Member: "m", End: 2})
		}},
		{"MarkBufferUnavailable", func(ctx context.Context) error { return store.MarkBufferUnavailable(ctx, [16]byte{1}) }},
		{"ClearBodyReferences", func(ctx context.Context) error {
			_, err := store.ClearBodyReferences(ctx, all[:1])
			return err
		}},
		{"ClearOverwrittenReferences", func(ctx context.Context) error {
			_, err := store.ClearOverwrittenReferences(ctx, "ring", all[1:3])
			return err
		}},
		{"PruneHistory", func(ctx context.Context) error {
			_, err := store.PruneHistory(ctx, later)
			return err
		}},
		{"PruneOwnedPosts", func(ctx context.Context) error {
			_, err := store.PruneOwnedPosts(ctx, later)
			return err
		}},
	}
	disk.fill()
	for range 2 { // At first nothing is held yet.
		for _, step := range expiry {
			if err := within(t, step.name, func() error { return step.run(context.Background()) }); !errors.Is(err, syscall.ENOSPC) {
				t.Errorf("%s on a full disk: %v", step.name, err)
			}
		}
	}
	disk.heal()
	waitForState(t, store, articles.Running)
	checkRules(t, store)

	disk.free.Store(1 << 20)
	waitForState(t, store, articles.Full)
	for _, step := range expiry {
		if err := within(t, step.name, func() error { return step.run(context.Background()) }); err != nil {
			t.Errorf("%s with 1 MB of space: %v", step.name, err)
		}
	}
	if bodies, history := checkRules(t, store); bodies != 1 || history != 1 {
		t.Errorf("%d bodies and %d entries in history, want 1", bodies, history)
	}
	if horizon, err := store.MetabufHorizon(t.Context(), "ring"); err != nil || horizon != all[2].HistoryID {
		t.Errorf("the horizon is %d, %v; want %d", horizon, err, all[2].HistoryID)
	}
	if _, owned, err := store.OwnedPostKey(t.Context(), messageID(3), "reader", start); owned || err != nil {
		t.Errorf("the owner is still there: %v, %v", owned, err)
	}
}

// After a failure, expiry returns the error too.
func TestExpiryOnAFailedDisk(t *testing.T) {
	t.Parallel()
	disk := newDisk()
	store := openOn(t, disk, articles.Options{})
	mustRecord(t, store, testArticle(1, "a"))
	disk.failOn("write", syscall.EIO)
	for range 2 {
		if err := within(t, "PruneHistory", func() error {
			_, err := store.PruneHistory(context.Background(), start.Add(10*week))
			return err
		}); !errors.Is(err, syscall.EIO) {
			t.Errorf("PruneHistory: %v", err)
		}
	}
}

// Marking a buffer that stops in the middle is finished by calling it again.
func TestInterruptedMarking(t *testing.T) {
	t.Parallel()
	disk := newDisk()
	store := openOn(t, disk, articles.Options{})
	const filed = 600 // Three pages.
	for n := range filed {
		mustRecord(t, store, testArticle(n, "a", "b"))
	}
	withdrawn := func() (count int) {
		for _, entry := range references(t, store) {
			if entry.Unavailable {
				count++
			}
		}
		return count
	}
	ctx, cancel := context.WithCancel(t.Context())
	stop := func(op string) error { // After the first page.
		cancel()
		return nil
	}
	disk.fault.Store(&stop)
	if err := store.MarkBufferUnavailable(ctx, [16]byte{1}); !errors.Is(err, context.Canceled) {
		t.Errorf("the interrupted call: %v", err)
	}
	if n := withdrawn(); n == 0 || n == filed {
		t.Errorf("%d of %d articles are withdrawn after an interrupted call", n, filed)
	}
	checkRules(t, store)
	if err := store.MarkBufferUnavailable(t.Context(), [16]byte{1}); err != nil {
		t.Fatal(err)
	}
	if n := withdrawn(); n != filed {
		t.Errorf("%d of %d articles are withdrawn", n, filed)
	}
	if summary, err := store.GroupSummary(t.Context(), "b"); err != nil || summary.Count != 0 || summary.High != filed {
		t.Errorf("GroupSummary = %+v, %v", summary, err)
	}
	checkRules(t, store)
}

// What is forgotten can be filed again at once.
func TestForgottenArticleIsFiledAgain(t *testing.T) {
	t.Parallel()
	store := openOn(t, newDisk(), articles.Options{})
	article := testArticle(1, "a")
	for range 2 {
		if err := store.Remember(t.Context(), article.History); err != nil {
			t.Fatal(err)
		}
		mustPrune(t, store, start.Add(3*week))
		wantKnown(t, store, article.MessageID, false)
	}
}

// Expiry shares its batches with filings, and the order in a batch counts.
func TestExpirySharesABatch(t *testing.T) {
	t.Parallel()
	store := openOn(t, newDisk(), articles.Options{})
	owned := func(n int, at time.Time) {
		article := testArticle(n, "a")
		article.ArrivedAt, article.PostedAt = at, at
		if err := store.Record(t.Context(), article, func(f articles.Filing) error {
			return f.RecordOwner(article.History, articles.PostOwnership{AccountID: "reader", ExpiresAt: at.Add(time.Hour)})
		}); err != nil {
			t.Error(err)
		}
	}
	owned(1, start)
	later := start.Add(10 * week)
	mustPrune(t, store, later)
	// This leaves a week that expiry forgets in a single change.
	mustClear(t, store, references(t, store))

	release := block(t, store)
	var all sync.WaitGroup
	all.Go(func() { mustPrune(t, store, later) })
	settle()
	all.Go(func() { mustRecord(t, store, testArticle(2, "a")) }) // Into the week that was just deleted.
	settle()
	release()
	all.Wait()
	wantKnown(t, store, messageID(1), false)
	wantKnown(t, store, messageID(2), true)
	checkRules(t, store)

	// A post whose ownership has ended is posted again before expiry runs.
	release = block(t, store)
	all.Go(func() { owned(1, later) })
	settle()
	all.Go(func() {
		if _, err := store.PruneOwnedPosts(t.Context(), later); err != nil {
			t.Error(err)
		}
	})
	settle()
	release()
	all.Wait()
	if _, found, err := store.OwnedPostKey(t.Context(), messageID(1), "reader", later); !found || err != nil {
		t.Errorf("the new owner is there: %v, %v", found, err)
	}
	if n, err := store.PruneOwnedPosts(t.Context(), later.Add(2*time.Hour)); n != 1 || err != nil {
		t.Errorf("PruneOwnedPosts = %d, %v; want 1", n, err)
	}
}

// Each round clears the one body of a week while the week is forgotten, or
// just after. Until the next expiry the ID must be known all the time, and
// then be gone.
func TestClearingWhileForgetting(t *testing.T) {
	t.Parallel()
	store := openOn(t, newDisk(), articles.Options{})
	for round := range 400 {
		article := testArticle(round, "a")
		article.ArrivedAt = thursday.Add(time.Duration(round) * week)
		article.PostedAt = article.ArrivedAt
		mustRecord(t, store, article)
		cutoff, entries := article.ArrivedAt.Add(3*week), references(t, store)
		forgotten := round%2 == 0
		if forgotten {
			mustPrune(t, store, cutoff)
		}
		var all sync.WaitGroup
		all.Go(func() {
			time.Sleep(time.Duration(round%20) * 2 * time.Microsecond)
			mustClear(t, store, entries)
		})
		if forgotten {
			for range 4 {
				all.Go(func() {
					for range 20 {
						wantKnown(t, store, article.MessageID, true)
					}
				})
			}
		} else {
			all.Go(func() { mustPrune(t, store, cutoff) })
		}
		all.Wait()
		checkRules(t, store)
		mustPrune(t, store, cutoff)
		if _, history := checkRules(t, store); history != 0 {
			t.Fatalf("round %d: %d entries in history", round, history)
		}
	}
}

// A reference names one record. If the article has another one, the reference
// is out of date and clears nothing.
func TestClearingNeedsTheSameToken(t *testing.T) {
	t.Parallel()
	store := openOn(t, newDisk(), articles.Options{})
	mustRecord(t, store, testArticle(1, "a"))
	entries := references(t, store)
	entries[0].Token.Position++
	if n, err := store.ClearBodyReferences(t.Context(), entries); err != nil || n != 0 {
		t.Errorf("cleared %d references, %v", n, err)
	}
	if _, err := store.Token(t.Context(), messageID(1)); err != nil {
		t.Error(err)
	}
}
