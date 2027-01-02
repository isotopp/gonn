package admission_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/counters"
	"github.com/isotopp/gonn/internal/storage"
)

// newPairSite is a transferSite whose metabuf default has the buffers default
// and extra. extra is current, as each new buffer.
func newPairSite(t *testing.T) (*transferSite, *storage.Manager) {
	t.Helper()
	var manager *storage.Manager
	s := newTransferSiteWith(t, t.TempDir(), articles.Options{}, discardDelivery{},
		func(o *admission.Options) { manager = o.Storage })
	addBuffer(t, manager, "extra")
	return s, manager
}

func addBuffer(t *testing.T, manager *storage.Manager, name string) {
	t.Helper()
	if _, err := manager.AddBuffer([]string{name, "1MiB", "default"}); err != nil {
		t.Fatal(err)
	}
	if err := manager.Sync(t.Context(), "", func(int64) error { return nil }); err != nil {
		t.Fatal(err)
	}
}

// expectBuffer checks which buffer an article is filed in.
func (s *transferSite) expectBuffer(id, want string) {
	s.t.Helper()
	token, err := s.history.Token(s.t.Context(), id)
	if err != nil {
		s.t.Fatal(err)
	}
	if buffer := s.service.State().Storage.Buffers[want]; buffer == nil || buffer.ID() != token.BufferID {
		s.t.Errorf("%s is not in buffer %s", id, want)
	}
}

// An article is in the gate of its buffer until its metadata is filed, so a
// retirement does not go ahead before that.
func TestARetirementWaitsForTheMetadataOfAnArticle(t *testing.T) {
	s, manager := newPairSite(t)
	const id = "<filed@example.net>"

	// Hold the article store, so the filing cannot end.
	held, hold := make(chan struct{}), make(chan struct{})
	holder := make(chan error, 1)
	go func() {
		holder <- s.history.Record(t.Context(), articles.Article{History: articles.History{
			MessageID: "<holder@example.net>", ArrivedAt: s.now, PostedAt: s.now}},
			func(articles.Filing) error { close(held); <-hold; return nil })
	}()
	<-held
	buffer := manager.Active().Buffers["extra"]
	before := buffer.End()
	filed := make(chan error, 1)
	go func() {
		result, err := s.file(id, s.date("Date", 0))
		if err == nil && result != counters.TransferAccepted {
			err = fmt.Errorf("the article is %v", result)
		}
		filed <- err
	}()
	for buffer.End() == before {
		select {
		case err := <-filed:
			close(hold)
			t.Fatalf("the filing ended while the article store was held: %v", err)
		case <-time.After(time.Millisecond):
		}
	}

	// The article is in the buffer now. If its filing had left the gate, this
	// would be time enough to retire the buffer. A machine that stalls for longer
	// hides the fault, but makes no false one.
	retired := make(chan error, 1)
	go func() {
		_, err := manager.RetireBuffer(t.Context(), []string{"extra"})
		retired <- err
	}()
	time.Sleep(50 * time.Millisecond)
	for _, settings := range manager.Active().Config.Buffers {
		if settings.Retired {
			t.Errorf("%s was retired while an article was being filed in it", settings.Name)
		}
	}
	close(hold)
	for _, done := range []chan error{holder, filed, retired} {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	s.expectBuffer(id, "extra")
}

// A filing that took its state before the buffers changed, and finds that it
// cannot use it, files into the published storage instead of being deferred.
func TestCommitWithAnOldStateUsesThePublishedStorage(t *testing.T) {
	commit := func(s *transferSite, state admission.State, id string, size int) {
		s.t.Helper()
		raw := transferArticle(transferGroup, id, s.date("Date", 0)) + strings.Repeat("x", size) + "\r\n"
		parsed, err := article.Parse([]byte(raw))
		if err != nil {
			s.t.Fatal(err)
		}
		got, err := s.service.Commit(s.t.Context(), state, admission.Article{
			Source: "upstream", Parsed: parsed, Raw: []byte(raw), Arrived: s.now,
			Filed: []string{transferGroup}, Destination: "default",
		})
		if err != nil || got.Result != counters.TransferAccepted {
			s.t.Fatalf("%s: %v, %v; want it accepted", id, got.Result, err)
		}
	}
	const id = "<late@example.net>"

	t.Run("the next member was retired", func(t *testing.T) {
		s, manager := newPairSite(t)
		old := s.service.State()
		if _, err := manager.RetireBuffer(t.Context(), []string{"extra"}); err != nil {
			t.Fatal(err)
		}
		// The turn of default has no room for a fourth, and in the old state
		// extra comes next.
		for i := range 3 {
			commit(s, s.service.State(), fmt.Sprintf("<%d@example.net>", i), 300<<10)
		}
		commit(s, old, id, 300<<10)
		s.expectBuffer(id, "default")
	})
	t.Run("a new member is current", func(t *testing.T) {
		s, manager := newPairSite(t)
		old := s.service.State()
		addBuffer(t, manager, "third")
		commit(s, old, id, 10)
		s.expectBuffer(id, "third")
	})
}
