package management_test

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/journal"
	"github.com/isotopp/gonn/internal/management"
	"github.com/isotopp/gonn/internal/metadata"
)

// A peer's change of its subscription is in the log and the journal, with what it was
// before. A peer cannot fill the journal with them.
func TestAPeersChangeIsInTheJournal(t *testing.T) {
	store, err := metadata.Open(t.Context(), filepath.Join(t.TempDir(), metadata.Filename))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	entries := journal.New(store, nil)
	h := newHarness(t, func(o *management.Options) { o.Journal = entries })
	var log bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(previous)
	put := func(requested string) {
		t.Helper()
		_, tag := h.get()
		if got := h.put(fmt.Sprintf(`{"requested":%q}`, requested), tag); got.status != http.StatusOK {
			t.Fatalf("%d: %s", got.status, got.body)
		}
	}
	put("local.beta")
	put("local.beta") // No change.
	for i := range 30 {
		put(fmt.Sprintf("local.g%d", i))
	}
	entries.Start()()
	list := func(kind metadata.JournalKind) []metadata.JournalEntry {
		t.Helper()
		got, err := store.Journal(t.Context(), metadata.JournalFilter{Kinds: []metadata.JournalKind{kind}, Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	// Each request has the password, and only the first of the day is entered.
	if logins := list(metadata.LoginEntry); len(logins) != 1 || logins[0].By != "peer upstream" || logins[0].Service != "management" ||
		logins[0].Address != "127.0.0.1" || !strings.HasSuffix(logins[0].Details, " username=feed-login") {
		t.Errorf("the logins are %+v", logins)
	}
	got := list(metadata.ChangeEntry)
	if len(got) != 20 {
		t.Errorf("%d entries; want 20", len(got))
	}
	first := got[len(got)-1]
	if first.Kind != metadata.ChangeEntry || first.By != "peer upstream" || first.Action != "peer.subscription.request" || first.About[0] != "upstream" ||
		first.Details != "username=feed-login" || first.Old != "requested=local.alpha,local.alpha.*" || first.New != "requested=local.beta" {
		t.Errorf("the first entry is %+v", first)
	}
	if n := strings.Count(log.String(), `msg="peer changed its subscription" peer=upstream username=feed-login old=`); n != 31 {
		t.Errorf("%d lines in the log; want 31:\n%s", n, log.String())
	}
}
