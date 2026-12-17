package reader

import (
	"testing"
	"time"
)

// HoldPosts is new with the package split (the daemon held its own lock
// before), and no daemon test changes the policy while a post is filing.
func TestHoldPostsWaitsForFilingPostAndKeepsNextOut(t *testing.T) {
	access := New(Options{}, Settings{})
	access.posts.RLock() // A post is being filed.
	held := make(chan func())
	go func() { held <- access.HoldPosts() }()
	select {
	case <-held:
		t.Fatal("HoldPosts returned while a post was filing")
	case <-time.After(50 * time.Millisecond):
	}
	access.posts.RUnlock()
	release := <-held

	filed := make(chan struct{})
	go func() {
		access.posts.RLock()
		access.posts.RUnlock()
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
	access := New(Options{}, Settings{})
	if _, ok := access.View(identity); ok {
		t.Fatal("reader allowed without an account")
	}
	access.Publish(Settings{Accounts: accounts, PathIdentity: "news.example"})
	view, ok := access.View(identity)
	if !ok || view.settings.PathIdentity != "news.example" {
		t.Fatalf("published settings not read: %+v, %v", view, ok)
	}
}
