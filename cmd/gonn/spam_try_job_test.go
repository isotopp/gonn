package main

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

	"gonn/internal/admission"
	"gonn/internal/articles"
	"gonn/internal/articles/articlestest"
	"gonn/internal/control"
	"gonn/internal/groups"
	"gonn/internal/spamfilter"
	"gonn/internal/spool"
	"gonn/internal/storage"
)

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
	r.hits = append(r.hits, result.(triedHit).MessageID)
	if r.onHit != nil {
		r.onHit()
	}
}

// tryingDaemon has articles, the oldest first, which arrived a day apart until now. The
// Message-ID of each is <0@x>, <1@x> and so on.
func tryingDaemon(t *testing.T, bodies ...string) *daemon {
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
	return &daemon{articles: history, storage: stored, admission: admission.New(admission.Options{
		Site: dir, Groups: catalogue, Storage: stored, Spam: spamfilter.New(spamfilter.DefaultSettings()),
	})}
}

// A whole try reports the known hits of its days, the latest first. The reply has the
// numbers, and not the hits once more.
func TestAWholeTryReportsItsHits(t *testing.T) {
	t.Parallel()
	s := tryingDaemon(t, "Our casino", "Our casino", "Our garden", "Our CASINO", "The casino")
	for days, want := range map[string]string{"30": "<4@x> <3@x> <1@x> <0@x> of 5", "4": "<4@x> <3@x> <1@x> of 4", "1": "<4@x> of 1"} {
		got := &reports{}
		try, err := s.trySpamRule(control.WithReporter(t.Context(), got), []string{"days=" + days, "field=body", "pattern=casino", "groups="})
		if err != nil {
			t.Fatal(err)
		}
		if said := fmt.Sprintf("%s of %d", strings.Join(got.hits, " "), got.looked); said != want {
			t.Errorf("%s days: %s; want %s", days, said, want)
		}
		if !try.Complete || try.Found != len(got.hits) || int64(try.Articles) != got.looked || try.Hits == nil || len(try.Hits) != 0 || try.Before != 0 {
			t.Errorf("%s days: %+v", days, try)
		}
	}
	for _, args := range [][]string{
		{"days=0", "field=body", "pattern=x"}, {"days=3651", "field=body", "pattern=x"}, {"days=", "field=body", "pattern=x"},
		{"days=7", "field=body", "pattern=("}, {"days=7", "field=body", "pattern=x", "days=8"},
	} {
		if _, err := s.trySpamRule(t.Context(), args); err == nil {
			t.Errorf("%q was taken", args)
		} else if _, words := refusalOf(err); !words {
			t.Errorf("%q: the browser gets no words for %v", args, err)
		}
	}
}

// A try that is stopped at its first hit looks at no further article, and says how many
// it had looked at.
func TestATryStoppedAfterItsFirstHit(t *testing.T) {
	t.Parallel()
	s := tryingDaemon(t, "Our casino", "Our casino", "Our casino", "Our garden")
	ctx, stop := context.WithCancel(t.Context())
	got := &reports{onHit: stop}
	_, err := s.trySpamRule(control.WithReporter(ctx, got), []string{"days=30", "field=body", "pattern=casino", "groups="})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("the try ended with %v", err)
	}
	if said := fmt.Sprint(got.hits, got.looked); said != "[<2@x>] 2" {
		t.Errorf("the try reported %s", said)
	}
}

// While a try rests or reads, nobody waits for the daemon's mutex.
func TestATryHoldsNoMutex(t *testing.T) {
	t.Parallel()
	s := tryingDaemon(t, "Our casino", "Our garden")
	got := &reports{}
	got.onHit = func() {
		if !s.mu.TryLock() {
			t.Error("the try reads with the daemon's mutex")
			return
		}
		s.mu.Unlock()
	}
	if _, err := s.trySpamRule(control.WithReporter(t.Context(), got), []string{"days=30", "field=body", "pattern=casino"}); err != nil || len(got.hits) != 1 {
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
	same("hits", example.Results, &[]triedHit{})
	same("numbers", example.Answer, &spamRuleTry{})
}
