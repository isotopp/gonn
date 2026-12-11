package nntp

import (
	"testing"
	"time"
)

// HoldPosts is new with the package split (the daemon held its own lock
// before), and no daemon test changes the policy while a post is filing.
func TestHoldPostsWaitsForFilingPostAndKeepsNextOut(t *testing.T) {
	access := NewAccess(Settings{})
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
	accounts := ReaderAccounts{"reader": {Username: "reader", Verifier: "v", AccountID: "id"}}
	identity := readerIdentity{username: "reader", verifier: "v", accountID: "id"}
	access := NewAccess(Settings{Readers: accounts})
	if _, ok := access.readerAccess(identity); ok {
		t.Fatal("reader allowed while the reader service is disabled")
	}
	access.Publish(Settings{Readers: accounts, ReaderEnabled: true, PathIdentity: "news.example"})
	view, ok := access.readerView(identity)
	if !ok || view.pathIdentity != "news.example" {
		t.Fatalf("published settings not read: %+v, %v", view, ok)
	}
}
