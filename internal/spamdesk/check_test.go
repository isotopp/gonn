package spamdesk

import (
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/spamfilter"
	"github.com/isotopp/gonn/internal/spamrules"
	"github.com/isotopp/gonn/internal/storage"
)

func checkingDesk(t *testing.T) *Desk {
	t.Helper()
	catalogue, err := groups.NewCatalogue([]groups.Group{{Name: "local.test"}})
	if err != nil {
		t.Fatal(err)
	}
	return New(Options{
		Admission:    admission.New(admission.Options{Site: t.TempDir(), Groups: catalogue, Storage: storage.Fixed(storage.Configuration{}, nil, nil), Spam: spamfilter.New(spamfilter.DefaultSettings())}),
		PathIdentity: func() string { return "" },
	})
}

// checked checks a rule. Each of parts is a name and its value.
func (d *Desk) checked(t *testing.T, parts ...string) RuleCheck {
	t.Helper()
	var rule spamrules.Rule
	var on Sample
	for _, part := range parts {
		name, value, _ := strings.Cut(part, "=")
		switch name {
		case "name":
			rule.Name = value
		case "field":
			rule.Field = spamrules.Field(value)
		case "pattern":
			rule.Pattern = value
		case "action":
			rule.Action = spamrules.Action(value)
		case "groups":
			rule.Groups = value
		case "until":
			rule.Until = spamrules.Date(value)
		case "id":
			on.MessageID = &value
		case "article":
			on.Text = &value
		default:
			t.Fatalf("a rule has no %q", name)
		}
	}
	answer, err := d.CheckRule(t.Context(), rule, on)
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
	s := checkingDesk(t)
	hostile := articleWith("Hi", "\U0001F3B0 <b>Our</b> \u202eCASINO\u202c\nand more\n")
	checkWebExample(t, "spam-rule-checks.json", map[string]RuleCheck{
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
	s := checkingDesk(t)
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
	s := checkingDesk(t)
	rule := []string{"name=a", "field=body", "pattern=abc"}
	for want, given := range map[string]string{
		"larger than 256 KiB": articleWith("x", strings.Repeat("a", maxCheckedArticle)),
		"no Message-ID":       "id=a1@example.org",
	} {
		if got := s.checked(t, append(rule, given)...); !got.Valid || got.Article == nil || !strings.Contains(got.Article.Problem, want) {
			t.Errorf("%+v; want %q", got.Article, want)
		}
	}
}

// Each field and each action, and a pattern of the largest size with one byte more.
func TestEachPartOfACheckedRule(t *testing.T) {
	t.Parallel()
	s := checkingDesk(t)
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
