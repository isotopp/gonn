package main

import (
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"gonn/internal/admission"
	"gonn/internal/groups"
	"gonn/internal/spamfilter"
	"gonn/internal/storage"
)

func checkingDaemon(t *testing.T) *daemon {
	t.Helper()
	catalogue, err := groups.NewCatalogue([]groups.Group{{Name: "local.test"}})
	if err != nil {
		t.Fatal(err)
	}
	return &daemon{admission: admission.New(admission.Options{Site: t.TempDir(), Groups: catalogue, Storage: storage.Fixed(storage.Configuration{}, nil, nil), Spam: spamfilter.New(spamfilter.DefaultSettings())})}
}

func (s *daemon) checked(t *testing.T, args ...string) spamRuleCheck {
	t.Helper()
	answer, err := s.checkSpamRule(t.Context(), args)
	if err != nil {
		t.Fatal(err)
	}
	return answer
}

// articleWith returns an article as somebody pastes it, with the lines of a text file.
func articleWith(subject, body string) string {
	return "article=Path: news.example.org!not-for-mail\nFrom: Eve <eve@example.org>\nNewsgroups: local.test,alt.test\nSubject: " + subject +
		"\nDate: Wed, 30 Dec 2026 11:25:01 +0000\nMessage-ID: <a1@example.org>\nMIME-Version: 1.0\nContent-Type: text/plain; charset=utf-8\n\n" + body
}

// fits returns the marked part of the excerpt, cut out as JavaScript does.
func (a checkedArticle) fits() string {
	text := utf16.Encode([]rune(a.Text))
	return string(utf16.Decode(text[a.Place.Start:a.Place.End]))
}

// The examples that the tests of the app use, one for each kind of answer.
func TestTheExamplesOfCheckedRules(t *testing.T) {
	t.Parallel()
	s := checkingDaemon(t)
	hostile := articleWith("Hi", "\U0001F3B0 <b>Our</b> \u202eCASINO\u202c\nand more\n")
	checkWebExample(t, "spam-rule-checks.json", map[string]spamRuleCheck{
		"wrong":     s.checked(t, "name=casino", "field=body", "pattern=\U0001F3B0 casino(", "action=report"),
		"parts":     s.checked(t, "name=a b", "field=body", "pattern=casino", "action=report", "groups=a..b", "until=soon", hostile),
		"notes":     s.checked(t, "name=digits", "field=body", `pattern=\d{30}`, "until=2020-01-31"),
		"fits":      s.checked(t, "name=casino", "field=body", "pattern=casino", "groups=local.*", hostile),
		"elsewhere": s.checked(t, "name=casino", "field=body", "pattern=casino", "groups=comp.*", hostile),
		"no-hit":    s.checked(t, "name=casino", "field=subject", "pattern=casino", hostile),
		"no-field":  s.checked(t, "name=casino", "field=host", "pattern=casino", hostile),
		"no-text":   s.checked(t, "name=casino", "field=body", "pattern=casino", "article=Hello"),
	})
}

// Places are counted as JavaScript counts, before and after characters that take two units.
func TestThePlacesOfACheckedRule(t *testing.T) {
	t.Parallel()
	s := checkingDaemon(t)
	for _, c := range []struct{ field, pattern, article, want string }{
		{"body", `\x{1F3B0}+`, articleWith("x", "a\U0001F600é\U0001F3B0\U0001F3B0b"), "\U0001F3B0\U0001F3B0"},
		{"subject", "win .", articleWith("=?UTF-8?Q?=F0=9F=8E=B0_Win_=F0=9F=8E=B0?=", "x"), "Win \U0001F3B0"},
		{"from", `eve@`, articleWith("x", "x"), "eve@"},
		{"url", `casino\.example/.`, articleWith("x", "\U0001F600 (see http://www.casino.example/\U0001F3B0)."), "casino.example/\U0001F3B0"},
		{"body", "needle.", articleWith("x", strings.Repeat("\U0001F600é\n", 3000)+"needle\U0001F3B0"+strings.Repeat("ü", 3000)), "needle\U0001F3B0"},
	} {
		got := s.checked(t, "name=a", "field="+c.field, "pattern="+c.pattern, c.article).Article
		if got == nil || got.Place == nil || got.fits() != c.want {
			t.Errorf("%s: %+v", c.pattern, got)
		} else if long := strings.HasPrefix(c.want, "needle"); got.Before != long || got.After != long || len(got.Text) > 2*shownAround+20 || !strings.Contains(got.Text, c.want) {
			t.Errorf("%s: %+v", c.pattern, got)
		}
	}
	if place := s.checked(t, "name=a", "field=body", "pattern=\U0001F3B0é[b-a]").Problems[0].Place; place == nil || *place != (textPlace{4, 7}) {
		t.Errorf("the place of the error is %v", place)
	}
	// A part that fits, and is longer than what is shown.
	got := s.checked(t, "name=a", "field=body", "pattern=(?s)é.*", articleWith("x", "é"+strings.Repeat("\U0001F600", 5000))).Article
	if !got.After || got.Place.End != units(got.Text) || len(got.Text) > shownFit+shownAround+4 {
		t.Errorf("%d bytes, %+v", len(got.Text), got.Place)
	}
}

func TestAnArticleThatCannotBeChecked(t *testing.T) {
	t.Parallel()
	s := checkingDaemon(t)
	rule := []string{"name=a", "field=body", "pattern=abc"}
	for want, given := range map[string]string{
		"larger than 256 KiB": articleWith("x", strings.Repeat("a", maxCheckedArticle)),
		"no Message-ID":       "id=a1@example.org",
	} {
		if got := s.checked(t, append(rule, given)...); !got.Valid || got.Article == nil || !strings.Contains(got.Article.Problem, want) {
			t.Errorf("%+v; want %q", got.Article, want)
		}
	}
	if _, err := s.checkSpamRule(t.Context(), []string{"since=x"}); err == nil {
		t.Error("an unknown part was taken")
	}
}

// Somebody types a pattern that never ends in other engines. gonn answers soon, and
// commands that need the daemon's mutex do not wait for it.
func TestACheckHoldsUpNobody(t *testing.T) {
	t.Parallel()
	s := checkingDaemon(t)
	text := articleWith("x", strings.Repeat("a", 64<<10))
	done := make(chan spamRuleCheck)
	began := time.Now()
	go func() {
		answer, _ := s.checkSpamRule(t.Context(), []string{"name=a", "field=body", "pattern=(a?){240}(a+)+b", text})
		done <- answer
	}()
	tries, held := 0, 0
	for {
		select {
		case answer := <-done:
			if answer.Article == nil || answer.Article.Problem != "" || answer.Article.Place != nil {
				t.Errorf("%+v", answer.Article)
			}
			// Nobody else has the mutex, so this does not depend on how busy the machine is.
			if took := time.Since(began); took > time.Minute || held > tries/2 {
				t.Errorf("the check took %s, and held the mutex at %d of %d looks", took, held, tries)
			}
			return
		default:
		}
		if tries++; s.mu.TryLock() {
			s.mu.Unlock()
		} else {
			held++
		}
		time.Sleep(100 * time.Microsecond)
	}
}

// Each field and each action, and a pattern of the largest size with one byte more.
func TestEachPartOfACheckedRule(t *testing.T) {
	t.Parallel()
	s := checkingDaemon(t)
	text := articleWith("Lunch", "see http://www.casino.example/\n")
	for field, want := range map[string]string{
		"from": "eve@example.org", "subject": "Lunch", "body": "see http", "url": "www.casino", "path": "news.example.org",
	} {
		for _, action := range []string{"report", "drop", "accept"} {
			got := s.checked(t, "name=a", "field="+field, "action="+action, "pattern="+want, text)
			if !got.Valid || got.Article == nil || got.Article.Place == nil || got.Article.fits() != want {
				t.Errorf("%s, %s: %+v", field, action, got)
			}
		}
	}
	posted := strings.Replace(text, "MIME-Version", "Injection-Info: news.example.org; posting-host=\"host.example\"\nMIME-Version", 1)
	if got := s.checked(t, "name=a", "field=host", "pattern=host\\.example", posted); got.Article == nil || got.Article.Place == nil {
		t.Errorf("host: %+v", got.Article)
	}

	largest := strings.Repeat("\U0001F3B0", 500)
	if got := s.checked(t, "name=a", "field=body", "pattern="+largest, articleWith("x", largest)); !got.Valid || got.Article.Place == nil || *got.Article.Place != (textPlace{0, 1000}) {
		t.Errorf("a pattern of 2000 bytes: %+v", got)
	}
	if got := s.checked(t, "name=a", "field=body", "pattern="+largest+"a"); got.Valid || got.Problems[0].Part != "pattern" || got.Problems[0].Place != nil {
		t.Errorf("a pattern of 2001 bytes: %+v", got)
	}
}
