package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// A user of the web newsreader finds an article of a peer, opens its thread, and
// can still search one group when the operator has switched the file off. The
// details are tested in internal/readerapi; this shows that the daemon hands its
// header file on.
func TestWebReaderSearch(t *testing.T) {
	t.Parallel()
	s := newSyncRoundSite(t)
	s.control("group", "add", "local.other")
	s.control("group", "add", "private.talk")
	s.control("reader", "groups", "reader-fixture", "local.*")
	s.offerWebReaders()
	conn, reader := dialIHAVEPeer(t, s.binary, s.site)
	defer conn.Close()
	for _, a := range []struct{ id, groups, subject, extra string }{
		{"<helmet@example.net>", "local.carried", "Fahrradhelm", ""},
		{"<private@example.net>", "private.talk", "Fahrradhelm", ""},
		{"<answer@example.net>", "private.talk,local.other", "=?utf-8?Q?F=C3=BCr?= Kinder", "References: <helmet@example.net>\r\n"},
	} {
		raw := strings.Replace(ihaveArticle(a.id, a.groups, time.Now(), a.extra, "text\r\n"), "Subject: Fixture", "Subject: "+a.subject, 1)
		offerArticle(t, conn, reader, a.id, raw, 235)
	}
	device := s.webDevice()
	device.login("fixture-reader", http.StatusOK)

	type found struct {
		Group     string
		Number    int64
		MessageID string
	}
	var answer struct {
		Hits      []found
		Thread    struct{ Articles []found }
		OnlyGroup string
	}
	get := func(path string) string {
		answer.Hits, answer.Thread.Articles, answer.OnlyGroup = nil, nil, ""
		if err := json.Unmarshal([]byte(device.call(http.StatusOK, "GET", path, "")), &answer); err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(fmt.Sprint(append(answer.Hits, answer.Thread.Articles...), " ", answer.OnlyGroup))
	}
	// 409 group_needed until the first look of the follower is over.
	waitUntil(t, "the articles in the header file", func() (bool, any) {
		got := get("search?author=poster&groups=local.other")
		return got == "[{local.other 1 <answer@example.net>}]", got
	})
	if got, want := get("search?subject=helm"), "[{local.carried 1 <helmet@example.net>}]"; got != want {
		t.Errorf("the search has %s; want %s", got, want)
	}
	if got, want := get("groups/local.carried/articles/1/thread"), "[{local.carried 1 <helmet@example.net>} {local.other 1 <answer@example.net>}]"; got != want {
		t.Errorf("the thread has %s; want %s", got, want)
	}

	s.control("config", "set", "search.enabled", "false")
	waitUntil(t, "a search without the file", func() (bool, any) {
		got := get("search?subject=fur&groups=local.other")
		return got == "[{local.other 1 <answer@example.net>}] local.other", got
	})
	if got := device.call(http.StatusConflict, "GET", "search?subject=fur", ""); !strings.Contains(got, `"group_needed"`) {
		t.Errorf("a search in all groups got %s", got)
	}
}
