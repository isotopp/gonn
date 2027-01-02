package spamfilter

import (
	"fmt"
	"testing"
	"time"

	"github.com/isotopp/gonn/internal/spamrules"
)

// ownPost is a post of a reader at this time.
func ownPost(t *testing.T, at time.Time, body string) Article {
	t.Helper()
	candidate := post{body: body, date: at}.article(t)
	candidate.Own = true
	return candidate
}

// Only body, binary and the rules look at posts, whatever the others would say.
func TestChecksOfPosts(t *testing.T) {
	settings := DefaultSettings()
	settings.CrosspostLimit, settings.SenderLimit, settings.HostLimit, settings.BodyLimit = 1, 1, 1, 1
	f := New(settings)
	f.PublishRules(rulesOf(t, spamrules.Rule{Name: "all", Field: spamrules.From, Pattern: "poster"}))
	for range 2 {
		candidate := post{headers: account, body: words, date: noon}.article(t)
		candidate.Own = true
		candidate.Parsed.Newsgroups = []string{"local.a", "local.b"}
		f.Check(candidate)
	}
	text := ""
	for _, body := range []string{words, yEnc} {
		for _, hit := range f.Check(ownPost(t, noon, body)).Hits {
			text += fmt.Sprintln(hit.Check, hit.Rule, hit.Count, hit.Limit, hit.Action)
		}
	}
	if want := "body  3 1 report\nrule all 0 0 report\nbinary  0 0 report\nrule all 0 0 report\n"; text != want {
		t.Errorf("%s; want %s", text, want)
	}
}

// Posts count together with the articles of peers. One that is refused does not
// count, and trying again does not keep the count from running out. The hits of
// the rules stay.
func TestRefusedPostsDoNotCount(t *testing.T) {
	f := New(only(Body))
	f.PublishRules(rulesOf(t, spamrules.Rule{Name: "watches", Field: spamrules.Body, Pattern: "watches"}))
	for i := range 5 {
		candidate := ownPost(t, noon, words)
		candidate.Own = i%2 == 0
		if f.Check(candidate).Drop {
			t.Fatalf("article %d is dropped", i+1)
		}
	}
	for at := noon; at.Before(noon.Add(bodyQuiet)); at = at.Add(10 * time.Minute) {
		verdict := f.Check(ownPost(t, at, words))
		if !verdict.Drop || verdict.Hits[0].Count != 6 {
			t.Fatalf("at %s: %+v", at, verdict)
		}
		f.Undo(verdict.Spared()) // A second time takes back the hit of the rule alone.
		f.Check(ownPost(t, at, words))
	}
	if hits := f.RuleHits(); len(hits) != 1 || hits[0].Hits != 5+12 {
		t.Errorf("hits of the rule: %+v", hits)
	}
	if verdict := f.Check(ownPost(t, noon.Add(bodyQuiet+time.Minute), words)); verdict.Drop {
		t.Errorf("after the quiet time: %+v", verdict)
	}
}
