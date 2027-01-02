package spamdesk

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/spamrules"
)

const (
	// maxCheckedArticle is the size of the text of an article for spam.rule.check in
	// bytes. The rules see less of it.
	maxCheckedArticle = 256 << 10
	// shownAround is how much of a field is shown before and after the part that fits,
	// and shownFit how much of that part, in bytes.
	shownAround = 400
	shownFit    = 2000
)

// RuleCheck is the reply of spam.rule.check, which has no command: what is wrong with
// a rule that somebody types, and whether it fits an article.
type RuleCheck struct {
	Valid    bool          `json:"valid"`
	Problems []ruleProblem `json:"problems"`
	// Notes are what is allowed, but may not be meant.
	Notes []string `json:"notes"`
	// Article is null if none was given, or if the rule is wrong in a part that matters
	// for it: the field, the pattern or the groups.
	Article *checkedArticle `json:"article"`
}

type ruleProblem struct {
	// Part is name, or a part of a rule, such as pattern.
	Part string `json:"part"`
	Text string `json:"text"`
	// Place is where in the pattern the error is, or null.
	Place *textPlace `json:"place"`
}

// textPlace is a part of a text, in units of UTF-16, as JavaScript counts.
type textPlace struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// checkedArticle says why a rule fits an article, or does not. It fits if Place is there,
// InGroups is true and Exempt is false.
type checkedArticle struct {
	// Problem is why gonn could not look at the article. Then there is nothing else.
	Problem string `json:"problem,omitempty"`
	// InGroups is false if the rule is not for the groups that the article names, and
	// Exempt true if the filter leaves the article out.
	InGroups bool `json:"in_groups"`
	Exempt   bool `json:"exempt"`
	// Text is a part of the field that the rule looks at: that around the first part
	// that fits, or else its beginning. It is empty if the article does not have the
	// field. Strangers wrote it, and nothing in it is replaced.
	Text string `json:"text"`
	// Before and After say that the field has more there.
	Before bool `json:"before"`
	After  bool `json:"after"`
	// Place is the part of Text that fits, or null. It can be empty, as for \b.
	Place *textPlace `json:"place"`
}

// Sample is the article to try a rule on: that with a Message-ID, or one in a text. Without
// both there is none.
type Sample struct {
	MessageID, Text *string
}

// CheckRule checks a rule, and tries it on an article if there is one. It holds no lock
// while it looks for the pattern.
func (d *Desk) CheckRule(ctx context.Context, rule spamrules.Rule, on Sample) (RuleCheck, error) {
	checked := spamrules.Check(rule, time.Now())
	answer := RuleCheck{
		Valid: len(checked.Problems) == 0, Problems: []ruleProblem{}, Notes: ruleNotes(rule, checked.Over, checked.OnEveryArticle),
	}
	for _, problem := range checked.Problems {
		shown := ruleProblem{Part: problem.Part, Text: problem.Text}
		if problem.End > 0 {
			shown.Place = placeIn(rule.Pattern, problem.Start, problem.End)
		}
		answer.Problems = append(answer.Problems, shown)
	}
	if on == (Sample{}) {
		return answer, nil
	}
	alone, err := spamrules.Alone(spamrules.Rule{Field: rule.Field, Pattern: rule.Pattern, Groups: rule.Groups})
	if err != nil {
		return answer, nil // The problems have it.
	}
	raw, problem, err := d.articleToCheck(ctx, on)
	if err != nil {
		return RuleCheck{}, err
	}
	if problem == "" {
		var explained spamrules.Explained
		var exempt bool
		if explained, exempt, err = d.admission.ExplainSpamRule(alone, raw, d.pathIdentity()); err == nil {
			answer.Article = excerptOf(explained)
			answer.Article.InGroups, answer.Article.Exempt = explained.InGroups, exempt
			return answer, nil
		}
		problem = "this is no article that gonn can read: " + err.Error()
	}
	answer.Article = &checkedArticle{Problem: problem}
	return answer, nil
}

// articleToCheck returns the article of a sample, or in words why there is none.
func (d *Desk) articleToCheck(ctx context.Context, on Sample) (raw []byte, problem string, err error) {
	switch {
	case on.Text != nil && len(*on.Text) > maxCheckedArticle:
		return nil, fmt.Sprintf("the article is larger than %d KiB", maxCheckedArticle>>10), nil
	case on.Text != nil:
		return WithLineEnds([]byte(*on.Text)), "", nil
	case !article.ValidMessageID(*on.MessageID):
		return nil, "this is no Message-ID, such as <a1@example.net>", nil
	}
	raw, _, err = d.admission.StoredArticle(ctx, *on.MessageID)
	switch {
	case errors.Is(err, admission.ErrUnreadable):
		return nil, admission.ErrUnreadable.Error(), nil
	case err == nil && raw == nil:
		return nil, "the article " + *on.MessageID + " is not here", nil
	}
	return raw, "", err
}

// excerptOf returns the part of a field to show.
func excerptOf(explained spamrules.Explained) *checkedArticle {
	text := string(explained.Text)
	from, to := characterAt(text, explained.Start-shownAround), characterAt(text, min(explained.End, explained.Start+shownFit)+shownAround)
	shown := &checkedArticle{Text: text[from:to], Before: from > 0, After: to < len(text)}
	if explained.Found {
		shown.Place = placeIn(shown.Text, explained.Start-from, min(explained.End, to)-from)
	}
	return shown
}

// characterAt returns the place in text at which the character begins that has the byte at
// place, or the nearest end of the text.
func characterAt(text string, place int) int {
	place = min(max(place, 0), len(text))
	for place > 0 && place < len(text) && !utf8.RuneStart(text[place]) {
		place--
	}
	return place
}

// placeIn turns places in bytes into those of JavaScript.
func placeIn(text string, start, end int) *textPlace {
	return &textPlace{units(text[:start]), units(text[:end])}
}

// units returns the length of a text in UTF-16.
func units(text string) (count int) {
	for _, r := range text {
		if count++; r > 0xFFFF {
			count++
		}
	}
	return count
}

// WithLineEnds returns an article with the line ends that it has in NNTP.
func WithLineEnds(raw []byte) []byte {
	raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	return bytes.ReplaceAll(raw, []byte("\n"), []byte("\r\n"))
}
