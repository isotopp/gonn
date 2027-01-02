package spamdesk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/articles/articlestest"
	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spamrules"
	"github.com/isotopp/gonn/internal/spool"
	"github.com/isotopp/gonn/internal/storage"
)

var casino = TriedRule{Described: spamrules.Rule{Field: "body", Pattern: "casino"}}

// reports is a control.Reporter that keeps all.
type reports struct {
	mu     sync.Mutex
	looked int64
	hits   []string
	onHit  func()
}

func (r *reports) Progress(done, _ int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.looked = done
}

func (r *reports) Result(result any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hits = append(r.hits, result.(TriedHit).MessageID)
	if r.onHit != nil {
		r.onHit()
	}
}

// tryingDesk has articles, the oldest first, which arrived a day apart until now. The
// Message-ID of each is <0@x>, <1@x> and so on.
func tryingDesk(t *testing.T, bodies ...string) *Desk {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "main.cycbuff")
	if err := spool.Create(path, 1<<20); err != nil {
		t.Fatal(err)
	}
	buffer, err := spool.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = buffer.Close() })
	history := articlestest.Open(t, dir, articles.Options{})
	for i, body := range bodies {
		id, arrived := fmt.Sprintf("<%d@x>", i), time.Now().Add(-time.Hour).AddDate(0, 0, i+1-len(bodies))
		token, err := buffer.Store([]byte("Path: a.example!not-for-mail\r\nFrom: Eve <eve@example.org>\r\nNewsgroups: local.test\r\nSubject: s\r\nDate: " +
			arrived.UTC().Format(time.RFC1123Z) + "\r\nMessage-ID: " + id + "\r\n\r\n" + body + "\r\n"))
		if err != nil {
			t.Fatal(err)
		}
		if err := history.Record(t.Context(), articles.Article{
			History: articles.History{MessageID: id, PostedAt: arrived, ArrivedAt: arrived},
			Body:    &articles.BodyMetadata{Token: token, Newsgroups: []string{"local.test"}, FiledGroups: []string{"local.test"}},
		}, nil); err != nil {
			t.Fatal(err)
		}
	}
	catalogue, err := groups.NewCatalogue([]groups.Group{{Name: "local.test"}})
	if err != nil {
		t.Fatal(err)
	}
	stored := storage.Fixed(storage.Configuration{}, map[string]*spool.Buffer{"main": buffer}, history)
	filter := spamfilter.New(spamfilter.DefaultSettings())
	return New(Options{
		Articles: history, Storage: stored, Rules: NewRuleBook(dir, filter, &sync.Mutex{}), PathIdentity: func() string { return "" },
		Admission: admission.New(admission.Options{Site: dir, Groups: catalogue, Storage: stored, Spam: filter}),
	})
}

// A whole try reports the known hits of its days, the latest first. The reply has the
// numbers, and not the hits once more.
func TestAWholeTryReportsItsHits(t *testing.T) {
	t.Parallel()
	s := tryingDesk(t, "Our casino", "Our casino", "Our garden", "Our CASINO", "The casino")
	for days, want := range map[int]string{30: "<4@x> <3@x> <1@x> <0@x> of 5", 4: "<4@x> <3@x> <1@x> of 4", 1: "<4@x> of 1"} {
		got := &reports{}
		try, err := s.TryAll(control.WithReporter(t.Context(), got), casino, days)
		if err != nil {
			t.Fatal(err)
		}
		if said := fmt.Sprintf("%s of %d", strings.Join(got.hits, " "), got.looked); said != want {
			t.Errorf("%d days: %s; want %s", days, said, want)
		}
		if !try.Complete || try.Found != len(got.hits) || int64(try.Articles) != got.looked || try.Hits == nil || len(try.Hits) != 0 || try.Before != 0 {
			t.Errorf("%d days: %+v", days, try)
		}
	}
}

// A try that is stopped at its first hit looks at no further article, and says how many
// it had looked at.
func TestATryStoppedAfterItsFirstHit(t *testing.T) {
	t.Parallel()
	s := tryingDesk(t, "Our casino", "Our casino", "Our casino", "Our garden")
	ctx, stop := context.WithCancel(t.Context())
	got := &reports{onHit: stop}
	_, err := s.TryAll(control.WithReporter(ctx, got), casino, 30)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("the try ended with %v", err)
	}
	if said := fmt.Sprint(got.hits, got.looked); said != "[<2@x>] 2" {
		t.Errorf("the try reported %s", said)
	}
}

// While a try rests or reads, nobody waits for the lock of the rules.
func TestATryHoldsNoLock(t *testing.T) {
	t.Parallel()
	s := tryingDesk(t, "Our casino", "Our garden")
	lock := s.rules.lock.(*sync.Mutex)
	rules, err := spamrules.Alone(spamrules.Rule{Name: "casino", Field: "body", Pattern: "casino"})
	if err != nil {
		t.Fatal(err)
	}
	s.rules.Use(rules)
	got := &reports{}
	got.onHit = func() {
		if !lock.TryLock() {
			t.Error("the try reads with the lock of the rules")
			return
		}
		lock.Unlock()
	}
	if _, err := s.TryAll(control.WithReporter(t.Context(), got), TriedRule{Name: rules.At(0).Name}, 30); err != nil || len(got.hits) != 1 {
		t.Errorf("%v, %v", got.hits, err)
	}
}

// The example that the tests of the app use has the hits and the answer as gonn makes them.
func TestTheExampleOfATry(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile("../../internal/adminapi/examples/spam-try.json")
	if err != nil {
		t.Fatal(err)
	}
	var example struct {
		Results, Answer json.RawMessage
	}
	if err := json.Unmarshal(text, &example); err != nil {
		t.Fatal(err)
	}
	same := func(name string, data json.RawMessage, value any) {
		t.Helper()
		if err := json.Unmarshal(data, value); err != nil {
			t.Fatal(err)
		}
		again, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		var got, want any
		if errors.Join(json.Unmarshal(again, &got), json.Unmarshal(data, &want)) != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("the %s of the example are\n%s\nand gonn makes\n%s", name, data, again)
		}
	}
	same("hits", example.Results, &[]TriedHit{})
	same("numbers", example.Answer, &Try{})
}
