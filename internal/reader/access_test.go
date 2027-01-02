package reader

import (
	"errors"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/storage"
)

// HoldPosts is new with the package split (the daemon held its own lock
// before), and no daemon test changes the policy while a post is filing.
func TestHoldPostsWaitsForFilingPostAndKeepsNextOut(t *testing.T) {
	access := New(Options{Storage: storage.Fixed(storage.Configuration{}, nil, nil)}, Settings{})
	leave, err := access.posts.Enter(t.Context()) // A post is being filed.
	if err != nil {
		t.Fatal(err)
	}
	full := errors.New("full")
	if _, err := access.HoldPosts(t.Context(), func() error { return full }); !errors.Is(err, full) {
		t.Fatalf("HoldPosts = %v; want why the post cannot be filed", err)
	}
	held := make(chan func())
	go func() {
		release, err := access.HoldPosts(t.Context(), func() error { return nil })
		if err != nil {
			t.Error(err)
		}
		held <- release
	}()
	select {
	case <-held:
		t.Fatal("HoldPosts returned while a post was filing")
	case <-time.After(50 * time.Millisecond):
	}
	leave()
	release := <-held

	filed := make(chan struct{})
	go func() {
		if leave, err := access.posts.Enter(t.Context()); err == nil {
			leave()
		}
		close(filed)
	}()
	select {
	case <-filed:
		t.Fatal("a post filed while HoldPosts was held")
	case <-time.After(50 * time.Millisecond):
	}
	release()
	<-filed
}

func TestPublishedSettingsDecideReaderAccess(t *testing.T) {
	accounts := Accounts{"reader": {Username: "reader", Verifier: "v", AccountID: "id"}}
	identity := Identity{username: "reader", verifier: "v", accountID: "id"}
	access := New(Options{Storage: storage.Fixed(storage.Configuration{}, nil, nil)}, Settings{})
	if _, ok := access.View(identity); ok {
		t.Fatal("reader allowed without an account")
	}
	access.Publish(Settings{Accounts: accounts, PathIdentity: "news.example"})
	view, ok := access.View(identity)
	if !ok || view.settings.PathIdentity != "news.example" {
		t.Fatalf("published settings not read: %+v, %v", view, ok)
	}
}
