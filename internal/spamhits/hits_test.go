package spamhits

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/spamfilter"
)

var noon = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

func open(t testing.TB, store Store, now time.Time) *List {
	t.Helper()
	list, err := Open(t.Context(), store, now)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func openStore(t testing.TB) *metadata.Store {
	t.Helper()
	store, err := metadata.Open(t.Context(), filepath.Join(t.TempDir(), metadata.Filename))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func add(l *List, at time.Time, id string, source Source, hits ...spamfilter.Hit) {
	l.Add(Article{MessageID: id, At: at, Source: source, Result: Accepted}, hits)
}

// ids are the Message-IDs of hits.
func ids(hits []Hit) (list []string) {
	for _, hit := range hits {
		list = append(list, hit.MessageID)
	}
	return list
}

func text(key string) spamfilter.Hit {
	return spamfilter.Hit{Check: spamfilter.Body, Count: 6, Limit: 5, Key: key, Action: spamfilter.Report}
}

func rule(name string) spamfilter.Hit {
	return spamfilter.Hit{Check: spamfilter.ByRule, Rule: name, Action: spamfilter.Drop}
}

var many = spamfilter.Hit{Check: spamfilter.Crosspost, Count: 15, Limit: 14, Action: spamfilter.Report}

// Everything that a hit has is in the list, the latest first, and also after a
// restart.
func TestList(t *testing.T) {
	store := openStore(t)
	l := open(t, store, noon)
	l.Add(Article{MessageID: "<1@x>", At: noon, Source: Source{Peer: "up"}, Result: Dropped}, []spamfilter.Hit{many, rule("casino")})
	l.Add(Article{MessageID: "<2@x>", At: noon.Add(time.Second), Source: Source{Account: "alice"}, Result: Refused}, []spamfilter.Hit{text("k")})
	want := []Hit{
		{SpamHit: metadata.SpamHit{ID: 3, At: noon.Add(time.Second), MessageID: "<2@x>", Check: "body", Key: "k", Count: 6, Limit: 5, Action: "report", Nth: 1, Result: Refused, Account: "alice"}},
		{SpamHit: metadata.SpamHit{ID: 2, At: noon, MessageID: "<1@x>", Check: "rule", Rule: "casino", Action: "drop", Nth: 1, Result: Dropped, Peer: "up"}},
		{SpamHit: metadata.SpamHit{ID: 1, At: noon, MessageID: "<1@x>", Check: "crosspost", Count: 15, Limit: 14, Action: "report", Nth: 1, Result: Dropped, Peer: "up"}},
	}
	for range 2 {
		got := l.Latest(noon)
		for i := range got {
			got[i].At = got[i].At.UTC()
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got\n%+v; want\n%+v", got, want)
		}
		if err := l.Save(t.Context(), noon); err != nil {
			t.Fatal(err)
		}
		l = open(t, store, noon)
	}
}

// A flood keeps its latest places, and the oldest of them says how many came
// before. Other hits stay, also those of the same articles.
func TestFlood(t *testing.T) {
	store := openStore(t)
	l := open(t, store, noon)
	up, other := Source{Peer: "up"}, Source{Peer: "other"}
	add(l, noon, "<old@x>", other, text("old"), rule("old"), many)
	const flood = MaxHits + 50
	for i := range flood {
		add(l, noon, fmt.Sprintf("<%d@x>", i), up, text("flood"), rule("flood"), many)
		if i == 70 {
			// What is stored may lose its place before the next time.
			if err := l.Save(t.Context(), noon); err != nil {
				t.Fatal(err)
			}
		}
	}
	add(l, noon, "<new@x>", up, text("new"))
	for range 2 {
		got := l.Latest(noon)
		if len(got) != 3*MaxOfKey+4 {
			t.Fatalf("%d hits", len(got))
		}
		if got[0].MessageID != "<new@x>" || got[1].MessageID != fmt.Sprintf("<%d@x>", flood-1) {
			t.Errorf("the latest are %q", ids(got[:2]))
		}
		if last := ids(got[len(got)-3:]); !reflect.DeepEqual(last, []string{"<old@x>", "<old@x>", "<old@x>"}) {
			t.Errorf("the oldest are %q", last)
		}
		earlier := map[string]int64{}
		for _, hit := range got {
			if hit.Earlier > 0 {
				if hit.MessageID != fmt.Sprintf("<%d@x>", flood-MaxOfKey) {
					t.Errorf("%s says that %d came before", hit.MessageID, hit.Earlier)
				}
				earlier[hit.Check] = hit.Earlier
			}
		}
		if n := int64(flood - MaxOfKey); !reflect.DeepEqual(earlier, map[string]int64{"body": n, "rule": n, "crosspost": n}) {
			t.Errorf("earlier hits: %v", earlier)
		}
		if err := l.Save(t.Context(), noon); err != nil {
			t.Fatal(err)
		}
		l = open(t, store, noon)
	}
}

// The oldest hits go if there are too many, or after 30 days.
func TestOldHitsGo(t *testing.T) {
	store := openStore(t)
	l := open(t, store, noon)
	for i := range MaxHits + 10 {
		add(l, noon.Add(time.Duration(i)*time.Second), fmt.Sprintf("<%d@x>", i), Source{Peer: "up"}, text(fmt.Sprint(i)))
	}
	got := l.Latest(noon)
	if len(got) != MaxHits || got[MaxHits-1].MessageID != "<10@x>" {
		t.Errorf("%d hits, the oldest is %s", len(got), got[len(got)-1].MessageID)
	}
	if len(l.keys) != MaxHits {
		t.Errorf("%d keys", len(l.keys))
	}
	if err := l.Save(t.Context(), noon); err != nil {
		t.Fatal(err)
	}
	later := noon.Add(maxAge + 20*time.Second)
	if got := l.Latest(later); len(got) != MaxHits-10 {
		t.Errorf("%d hits after 30 days", len(got))
	}
	if err := l.Save(t.Context(), later); err != nil {
		t.Fatal(err)
	}
	if got := open(t, store, noon).Latest(noon); len(got) != MaxHits-10 {
		t.Errorf("%d hits are stored after 30 days", len(got))
	}
}

// failsAfter is a store that has saved everything and says that it has not.
type failsAfter struct {
	Store
	fail bool
}

func (s *failsAfter) ChangeSpamHits(ctx context.Context, added []metadata.SpamHit, gone []int64, last int64) error {
	err := s.Store.ChangeSpamHits(ctx, added, gone, last)
	if err == nil && s.fail {
		err = errors.New("no answer to the commit")
	}
	return err
}

// A save that took effect although it failed does not stop the later ones, and what
// has left the list since does not stay in the store.
func TestSaveAfterACommitThatSeemedToFail(t *testing.T) {
	store := &failsAfter{Store: openStore(t)}
	l := open(t, store, noon)
	up := Source{Peer: "up"}
	add(l, noon, "<saved@x>", up, text("saved"))
	if err := l.Save(t.Context(), noon); err != nil {
		t.Fatal(err)
	}
	store.fail = true
	add(l, noon, "<first@x>", up, text("flood"))
	add(l, noon, "<other@x>", up, text("other"))
	if err := l.Save(t.Context(), noon); err == nil {
		t.Fatal("the save did not fail")
	}
	store.fail = false
	for range MaxOfKey { // The first one loses its place.
		add(l, noon, "<flood@x>", up, text("flood"))
	}
	if err := l.Save(t.Context(), noon); err != nil {
		t.Fatal(err)
	}
	stored, err := store.SpamHits(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != MaxOfKey+2 || stored[0].MessageID != "<saved@x>" || stored[1].MessageID != "<other@x>" {
		t.Errorf("%d hits are stored, the oldest are %s and %s", len(stored), stored[0].MessageID, stored[1].MessageID)
	}
}

func BenchmarkAddFlood(b *testing.B) {
	l := New()
	hits := []spamfilter.Hit{text("flood"), rule("flood")}
	article := Article{MessageID: "<some-message-id-of-usual-length@example.net>", At: noon, Source: Source{Peer: "up"}, Result: Dropped}
	b.ReportAllocs()
	for b.Loop() {
		l.Add(article, hits)
	}
}
