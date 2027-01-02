package spamfilter

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/article"
)

// posted is an article for these groups.
func posted(t testing.TB, newsgroups, body string) Article {
	t.Helper()
	raw := "Path: upstream.example!not-for-mail\r\nFrom: Poster <poster@example.net>\r\nNewsgroups: " + newsgroups +
		"\r\nSubject: Test\r\nMessage-ID: <1@example.net>\r\nDate: Tue, 29 Dec 2026 12:00:00 +0000\r\n\r\n" + body
	parsed, err := article.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return Article{Parsed: parsed, Raw: []byte(raw), Arrived: parsed.PostedAt}
}

// countless are the settings without the checks that count.
func countless() Settings {
	settings := DefaultSettings()
	settings.Body, settings.Sender, settings.Host = Off, Off, Off
	return settings
}

// manyGroups names n groups.
func manyGroups(n int) string {
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("local.g%d", i)
	}
	return strings.Join(names, ",")
}

func TestCrosspost(t *testing.T) {
	f := New(DefaultSettings())
	for groups, hits := range map[string][]Hit{
		manyGroups(14):               nil,
		manyGroups(15):               {{Check: Crosspost, Count: 15, Limit: 14, Action: Report}},
		manyGroups(14) + ",local.g1": nil, // A group counts once.
	} {
		if got := f.Check(posted(t, groups, "text\r\n")); !reflect.DeepEqual(got.Hits, hits) || got.Drop {
			t.Errorf("%s: %+v; want %+v", groups, got, hits)
		}
	}
	// Followup-To makes no difference.
	followup := posted(t, manyGroups(15), "")
	followup.Parsed.Headers.Set("Followup-To", "local.g1")
	if got := f.Check(followup); len(got.Hits) != 1 {
		t.Errorf("with Followup-To: %+v", got)
	}
}

// All checks run, and one that drops is enough. New settings take effect at once.
func TestModes(t *testing.T) {
	settings := countless()
	f := New(settings)
	both := posted(t, manyGroups(15), yEnc)
	for _, c := range []struct {
		crosspost, binary Mode
		drop              bool
		hits              int
	}{{Report, Report, false, 2}, {Drop, Report, true, 2}, {Report, Drop, true, 2}, {Off, Drop, true, 1}, {Off, Off, false, 0}} {
		settings.Crosspost, settings.Binary = c.crosspost, c.binary
		f.Publish(settings)
		got := f.Check(both)
		if got.Drop != c.drop || len(got.Hits) != c.hits {
			t.Errorf("crosspost %s, binary %s: %+v", c.crosspost, c.binary, got)
		}
		both.ReportOnly = true
		if got := f.Check(both); got.Drop || len(got.Hits) != c.hits || c.hits > 0 && got.Hits[c.hits-1].Action != Report {
			t.Errorf("crosspost %s, binary %s, report only: %+v", c.crosspost, c.binary, got)
		}
		both.ReportOnly = false
	}
}

func TestExemption(t *testing.T) {
	settings := DefaultSettings()
	f := New(settings)
	candidate := posted(t, manyGroups(15), "")
	candidate.Moderated = true
	if got := f.Check(candidate); len(got.Hits) != 0 {
		t.Errorf("moderated: %+v", got)
	}
	settings.ExemptModerated = false
	f.Publish(settings)
	if got := f.Check(candidate); len(got.Hits) != 1 {
		t.Errorf("moderated, without the exemption: %+v", got)
	}
}

// What a check counted is taken back, also if the article is spared.
func TestUndo(t *testing.T) {
	f := New(DefaultSettings())
	count := 0
	f.checks = []check{{Crosspost, func(s *subject) finding {
		count++
		s.onUndo(func() { count-- })
		return counted(count, 1)
	}}}
	candidate := posted(t, "local.test", "")
	f.Check(candidate)
	verdict := f.Check(candidate)
	if !reflect.DeepEqual(verdict.Hits, []Hit{{Check: Crosspost, Count: 2, Limit: 1, Action: Report}}) {
		t.Errorf("the second article: %+v", verdict)
	}
	f.Undo(verdict.Spared())
	if count != 1 {
		t.Errorf("%d counted; want 1", count)
	}
}

func TestInvalidSettings(t *testing.T) {
	for want, change := range map[string]func(*Settings){
		"spam.crosspost must be off, report or drop": func(s *Settings) { s.Crosspost = "on" },
		"spam.binary must be off, report or drop":    func(s *Settings) { s.Binary = "" },
		"spam.crosspost-limit must be positive":      func(s *Settings) { s.CrosspostLimit = 0 },
		"spam.body-followup-limit must be positive":  func(s *Settings) { s.BodyFollowupLimit = 0 },
		"spam.host-limit must be positive":           func(s *Settings) { s.HostLimit = -1 },
		"spam.binary-groups must be a group pattern": func(s *Settings) { s.BinaryGroups = "a..b" },
	} {
		settings := DefaultSettings()
		if err := settings.Validate(); err != nil {
			t.Fatal(err)
		}
		change(&settings)
		if err := settings.Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v; want %q", err, want)
		}
	}
}

// Each check of the settings has a function.
func TestEveryCheckRuns(t *testing.T) {
	var names []Check
	for _, check := range checks {
		names = append(names, check.name)
	}
	var settings []Check
	for _, check := range DefaultSettings().Checks() {
		settings = append(settings, check.Check)
	}
	if !reflect.DeepEqual(names, settings) {
		t.Errorf("functions for %q, settings for %q", names, settings)
	}
}
