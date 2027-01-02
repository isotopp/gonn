package storage

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/spool"
)

// A pass that cannot read the references says so, and the next one clears them
// also if the buffer has not moved on.
func TestWrapSweepReportsAReadError(t *testing.T) {
	manager, history := openBroken(t)
	var buffer *Buffer
	for n := 0; buffer == nil || buffer.OverwrittenBefore() == 0; n++ {
		active := manager.Active()
		token, release, err := manager.Store(t.Context(), active, "default", make([]byte, 8<<10), spool.Token{})
		if err != nil {
			t.Fatal(err)
		}
		at := time.Now()
		err = history.ArticleStore.(*articles.Store).Record(t.Context(), articles.Article{
			History: articles.History{MessageID: fmt.Sprintf("<%d@example.net>", n), PostedAt: at, ArrivedAt: at},
			Body:    &articles.BodyMetadata{Token: token, Newsgroups: []string{"a"}, FiledGroups: []string{"a"}},
		}, nil)
		release()
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range active.Buffers {
			if b.ID() == token.BufferID {
				buffer = b
			}
		}
	}
	sweeper := manager.NewWrapSweeper()
	broken := errors.New("cannot read")
	history.unread.Store(&broken)
	if _, err := sweeper.Run(t.Context()); !errors.Is(err, broken) {
		t.Fatalf("Run = %v; want the read error", err)
	}
	history.unread.Store(nil)
	if cleared, err := sweeper.Run(t.Context()); err != nil || cleared == 0 {
		t.Fatalf("the next Run = %d, %v; want references cleared", cleared, err)
	}
}
