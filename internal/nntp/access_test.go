package nntp

import (
	"errors"
	"testing"
	"time"
)

// HoldPosts is new with the package split (the daemon held its own lock
// before), and no daemon test changes the policy while a post is filing.
func TestHoldPostsWaitsForFilingPostAndKeepsNextOut(t *testing.T) {
	access := NewAccess(Settings{})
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
