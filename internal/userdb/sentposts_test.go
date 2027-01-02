package userdb_test

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/isotopp/gonn/internal/userdb"
)

// The note of a post survives the closing of the database. It is replaced,
// removed, and forgotten after its lifetime.
func TestSentPosts(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		set := userdb.Open(dir)
		db, err := set.Borrow(t.Context(), alice)
		if err != nil {
			t.Fatal(err)
		}
		const id = "<first@news.example>"
		check := func(id string, want userdb.SentPost, found bool) {
			t.Helper()
			got, ok, err := db.SentPost(t.Context(), id)
			if err != nil || ok != found || got != want {
				t.Fatalf("%s: %+v, %t, %v; want %+v, %t", id, got, ok, err, want, found)
			}
		}
		keep := func(post userdb.SentPost) {
			t.Helper()
			if err := db.KeepSentPost(t.Context(), post); err != nil {
				t.Fatal(err)
			}
		}
		check(id, userdb.SentPost{}, false)
		post := userdb.SentPost{MessageID: id, Content: [32]byte{31: 7}, State: userdb.PostMailing}
		keep(post)
		post.State = userdb.PostMailed
		keep(post)
		db.Return()
		if err := set.Close(); err != nil {
			t.Fatal(err)
		}
		set = userdb.Open(dir)
		defer set.Close()
		if db, err = set.Borrow(t.Context(), alice); err != nil {
			t.Fatal(err)
		}
		defer db.Return()
		check(id, post, true)

		time.Sleep(userdb.SentPostLifetime)
		next := userdb.SentPost{MessageID: "<next@news.example>", State: userdb.PostFiling}
		keep(next)
		check(id, userdb.SentPost{}, false)
		check(next.MessageID, next, true)
		for range 2 {
			if err := db.RemoveSentPost(t.Context(), next.MessageID); err != nil {
				t.Fatal(err)
			}
		}
		check(next.MessageID, userdb.SentPost{}, false)
	})
}
