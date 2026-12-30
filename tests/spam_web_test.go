package tests

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// webSpamArticle has what the tests read of GET /admin/api/spam/article.
type webSpamArticle struct {
	Fate       string
	Unreadable bool
	Hits       []struct{ Check, Rule, Peer, Account, Result string }
	Article    *struct {
		Text        string
		Attachments []struct{ Name string }
	}
	Traits     []struct{ Kind, Field, Pattern string }
	RuleGroups string `json:"rule_groups"`
}

func (b *adminBrowser) spamArticle(id string) (article webSpamArticle) {
	b.t.Helper()
	if err := json.Unmarshal([]byte(b.call(200, "GET", "/admin/api/spam/article?id="+url.QueryEscape(id), "")), &article); err != nil {
		b.t.Fatal(err)
	}
	return article
}

// sameFate checks that the browser says of an article what the command says.
func sameFate(t *testing.T, b *adminBrowser, gonn func(...string) string, id, want string) webSpamArticle {
	t.Helper()
	article := b.spamArticle(id)
	first, _, _ := strings.Cut(gonn("spam", "show", id), "\n")
	if article.Fate != want || first != id+": "+want {
		t.Errorf("%s: the browser says %q, the command %q; want %q", id, article.Fate, first, want)
	}
	return article
}

type webSpamHits struct {
	Found, Total int
	Rows         []struct {
		ID        int64
		MessageID string `json:"message_id"`
		Check     string
		Hits      int
		Sender    *string
		Opened    []struct {
			MessageID string `json:"message_id"`
		}
	}
	Until, Next int64
}

func (b *adminBrowser) spamHits(query string) (hits webSpamHits) {
	b.t.Helper()
	if err := json.Unmarshal([]byte(b.call(200, "GET", "/admin/api/spam/hits?"+query, "")), &hits); err != nil {
		b.t.Fatal(err)
	}
	return hits
}

// checkSpamOnTheWeb goes from the hits of TestSpamHits to an article and to a rule
// that finds it again, with an article that attacks whoever reads it. <yenc@x.example>
// was withdrawn.
func checkSpamOnTheWeb(t *testing.T, kris *adminBrowser, gonn func(...string) string, send func(id, newsgroups, header, body string), offer func(id, raw string)) {
	t.Helper()
	sameFate(t, kris, gonn, "<never@x.example>", "gonn does not know this Message-ID")
	sameFate(t, kris, gonn, "<body1@x.example>", "accepted, and is in local.a")
	if gone := sameFate(t, kris, gonn, "<yenc@x.example>", "accepted, but not here any more"); gone.Article != nil || len(gone.Traits) != 0 || len(gone.Hits) != 1 {
		t.Errorf("a withdrawn article: %+v", gone)
	}
	if dropped := sameFate(t, kris, gonn, "<casino@x.example>", "dropped, with a copy in the group spam"); dropped.Article == nil || dropped.Hits[0].Rule != "casino" || dropped.Hits[0].Peer != "upstream" || dropped.RuleGroups != "local.a" {
		t.Errorf("a dropped article: %+v", dropped)
	}
	send("<gone@x.example>", "local.a", "", "A text that nobody has a complaint about, and that is taken back.\r\n"+strings.Repeat("\r\n", 20))
	send("<cancel2@x.example>", "local.a", "Control: cancel <gone@x.example>\r\n", "cancel\r\n")
	sameFate(t, kris, gonn, "<gone@x.example>", "gonn knows the Message-ID, but has no article: it was dropped, rejected or withdrawn, or is gone")
	kris.call(422, "GET", "/admin/api/spam/article?id=body1", "")

	const evil = "<evil/'$x@x.example>"
	html := strings.Replace(ihaveArticle(evil, "local.a,local.b", time.Now(), "",
		"<script>boom()</script><p>Our <b>casi</b>no &#x202E;evil <a href=\"http://pay.example/?a=[1]&amp;b=$\">bank</a><img src=\"http://track.example/1.gif\"></p>\r\n"), "text/plain", "text/html", 1)
	offer(evil, html)
	article := kris.spamArticle(evil)
	if article.Article == nil || !strings.Contains(article.Article.Text, "[U+202E]evil bank <http://pay.example/?a=[1]&b=$>") || strings.Contains(article.Article.Text, "boom") || strings.Contains(article.Article.Text, "track") {
		t.Fatalf("the hostile article: %+v", article)
	}
	// The command takes each pattern, and the filter finds the article with it.
	kinds := []string{}
	for _, trait := range article.Traits {
		kinds = append(kinds, trait.Kind)
		if trait.Kind == "link" {
			gonn("spam", "rule", "add", "pay", "--field", trait.Field, "--pattern", trait.Pattern, "--groups", article.RuleGroups)
			if out := gonn("spam", "test", evil); !strings.Contains(out, "rule pay") {
				t.Errorf("the pattern %s: %s", trait.Pattern, out)
			}
		}
	}
	if want := []string{"address", "sender", "subject", "link"}; !slices.Equal(kinds, want) {
		t.Errorf("the traits are %q; want %q", kinds, want)
	}

	hits := kris.spamHits("check=rule&action=drop")
	if hits.Found < 1 || hits.Rows[0].MessageID != evil || hits.Rows[0].Sender == nil {
		t.Errorf("the hits of rules: %+v", hits)
	}
	send("<again1@x.example>", "local.a", "", "one line\r\n")
	send("<again2@x.example>", "local.a", "", "another line\r\n")
	flood := kris.spamHits("check=sender").Rows
	if len(flood) != 3 || flood[0].MessageID != "<again2@x.example>" || flood[0].Hits != 3 || flood[0].Opened != nil {
		t.Fatalf("the flood: %+v", flood)
	}
	if opened := kris.spamHits(fmt.Sprint("check=sender&open=", flood[0].ID)).Rows; len(opened) != 3 || len(opened[0].Opened) != 3 || opened[1].Opened != nil {
		t.Errorf("the opened flood: %+v", opened)
	}

	// The copy goes, and the hit stays.
	send("<cancel3@x.example>", "local.a", "Control: cancel <casino@x.example>\r\n", "cancel\r\n")
	if article := sameFate(t, kris, gonn, "<casino@x.example>", "dropped; there is no copy, or not any more"); article.Article != nil || len(article.Hits) != 1 {
		t.Errorf("without a copy: %+v", article)
	}
}
