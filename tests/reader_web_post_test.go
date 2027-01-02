package tests

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/withdrawal"
)

// A post from the web reaches a newsreader and a peer. Sent again after a
// restart it is the same article. Its author cancels it, for both.
func TestWebPostReachesReadersAndPeersAndIsCancelled(t *testing.T) {
	t.Parallel()
	s := newSyncRoundSite(t)
	peer := s.downstream
	s.control("peer", "resume", "down", "outbound")
	s.offerWebReaders()

	phone := s.webDevice()
	phone.login("fixture-reader", http.StatusOK)
	phone.call(http.StatusNoContent, "PUT", "settings", `{"post-identity":{"name":"Jürgen, Köln","address":"reader@example.net"}}`)
	const post = `{"key":"kq3Wm0v7Yt5sJx9LrB2cNg","groups":["local.carried"],"subject":"Grüner Tee","text":"Grün.\n.dot\n-- \nJürgen"}`
	send := func() string {
		t.Helper()
		var answer struct{ MessageID, Result string }
		if err := json.Unmarshal([]byte(phone.call(http.StatusOK, "POST", "articles", post)), &answer); err != nil || answer.Result != "filed" {
			t.Fatalf("the answer %+v, %v", answer, err)
		}
		return answer.MessageID
	}
	id := send()

	accounts, err := reader.ReadAccounts(filepath.Join(s.site, "nnrp"))
	if err != nil {
		t.Fatal(err)
	}
	received := peer.receive(t)
	if _, body, _ := strings.Cut(string(received.raw), "\r\n\r\n"); received.id != id || body != "Grün.\r\n.dot\r\n-- \r\nJürgen\r\n" {
		t.Errorf("the peer got %s:\n%s", received.id, received.raw)
	}
	if strings.Contains(string(received.raw), accounts["reader-fixture"].AccountID) {
		t.Error("the article names the account")
	}
	sent, err := article.Parse(received.raw)
	if err != nil {
		t.Fatal(err)
	}

	// Before gonn has noted the peer's answer, it would offer the article
	// again after the restart.
	waitDownstreamQueueEmpty(t, s.site)
	s.restart()
	phone.locate()
	if again := send(); again != id {
		t.Errorf("sent again: %s; want %s", again, id)
	}
	conn, read := s.newsreader()
	defer conn.Close()
	if lines := browseLines(t, conn, read, "ARTICLE "+id, "220"); !slices.Contains(lines, "Grün.") ||
		!slices.Contains(lines, "From: =?UTF-8?B?SsO8cmdlbiwgS8O2bG4=?= <reader@example.net>") {
		t.Errorf("the newsreader got\n%s", strings.Join(lines, "\n"))
	}
	checkBrowseLines(t, conn, read, "LIST COUNTS local.carried", "215", "local.carried 1 1 1 y")

	for range 2 {
		phone.call(http.StatusNoContent, "POST", "articles/cancel", `{"messageId":"`+id+`"}`)
	}
	browseResponse(t, conn, read, "STAT "+id, "430")
	phone.call(http.StatusNotFound, "POST", "articles/cancel", `{"messageId":"<unknown@example.net>"}`)
	// The restart also ended a connection, which the peer reports.
	received = peer.receive(t)
	for received.kind != "article" {
		received = peer.receive(t)
	}
	cancel, err := article.Parse(received.raw)
	if err != nil {
		t.Fatal(err)
	}
	if cancel.Headers.Get("Control") != "cancel "+id || !withdrawal.Matches(cancel.Headers.Values("Cancel-Key"), sent.Headers.Values("Cancel-Lock")) {
		t.Errorf("the peer got the cancel %v", cancel.Headers)
	}
}
