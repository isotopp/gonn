package journal

import (
	"context"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/metadata"
)

type storeFunc func(entry metadata.JournalEntry)

func (f storeFunc) AddJournalEntry(_ context.Context, entry metadata.JournalEntry) error {
	f(entry)
	return nil
}

func (storeFunc) PutFailedLogins(context.Context, []*metadata.JournalEntry) error { return nil }
func (storeFunc) ForgetReaderLogins(context.Context, string) error                { return nil }

func TestTheWriterNeverWaitsAndWritesTheRestAtTheEnd(t *testing.T) {
	t.Parallel()
	var got []metadata.JournalEntry
	begun, goOn := make(chan struct{}, waiting+1), make(chan struct{})
	w := New(storeFunc(func(entry metadata.JournalEntry) {
		begun <- struct{}{}
		<-goOn
		got = append(got, entry)
	}), nil)
	stop := w.Start()
	w.Enter(metadata.JournalEntry{Action: "first"})
	<-begun
	for range waiting + 5 { // The store hangs.
		w.Enter(metadata.JournalEntry{Action: "next", At: time.Unix(1, 0)})
	}
	if lost := w.lost.Load(); lost != 5 {
		t.Errorf("%d are lost; want 5", lost)
	}
	close(goOn)
	stop()
	if len(got) != waiting+1 || got[0].Action != "first" || got[0].At.IsZero() || !got[1].At.Equal(time.Unix(1, 0)) {
		t.Errorf("%d entries, the first %+v", len(got), got[0])
	}
	(*Writer)(nil).Enter(metadata.JournalEntry{})
}
