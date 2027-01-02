package readerapi

import (
	"context"
	"strings"
	"time"

	"github.com/isotopp/gonn/internal/articletext"
	"github.com/isotopp/gonn/internal/groups"
	"github.com/isotopp/gonn/internal/reader"
	"github.com/isotopp/gonn/internal/threads"
	"github.com/isotopp/gonn/internal/userdb"
)

// Strangers write everything that rules compare. So a rule compares whole
// values, by a key that is looked up: 1,000 rules cost an article as much as
// one does, whatever it and the rules hold.

const (
	// maxRuleSubject is how many characters of a base subject count. A menu
	// cuts subjects off after a few more, so a rule can be made from the
	// subject it shows.
	maxRuleSubject = 150
	// maxRuleAddress is the longest address of RFC 5321.
	maxRuleAddress = 254
)

// threadValue returns the Message-ID a rule for a thread is about, or an
// empty text if value is none.
func threadValue(value string) string {
	value = strings.TrimSpace(value)
	if ids := threads.References(value, ""); len(ids) != 1 || ids[0] != value {
		return ""
	}
	return value
}

// subjectValue returns the base subject a rule is about. It is empty for one
// like "Re:", which would match every article without a subject.
func subjectValue(value string) string {
	return firstCharacters(threads.BaseSubject(value), maxRuleSubject)
}

// subjectKey returns what rules compare of a decoded subject.
func subjectKey(subject string) string {
	return firstCharacters(threads.SubjectKey(subject), maxRuleSubject)
}

// firstCharacters cuts a text off, without a space at the end.
func firstCharacters(text string, limit int) string {
	count := 0
	for at := range text {
		if count == limit {
			return strings.TrimRight(text[:at], " ")
		}
		count++
	}
	return text
}

// authorValue returns the address a rule for an author is about, or an empty
// text if value has none. value can be a whole From field.
func authorValue(value string) string {
	_, address := articletext.SplitAuthor(value)
	if at := strings.LastIndexByte(address, '@'); at < 1 || at == len(address)-1 ||
		len(address) > maxRuleAddress || strings.ContainsFunc(address, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return ""
	}
	return address
}

// authorKey returns what rules compare of an address. Only the letters of
// ASCII have no case: folding others would make different addresses equal.
func authorKey(address string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, address)
}

// rulebook is what a user wants done with the articles of one group.
type rulebook struct {
	threads, subjects, authors map[string]effects
	// own has the Message-IDs of the user's posts.
	own map[string]bool
}

// effects are the rules that apply, as their IDs: the oldest that selects,
// and the oldest that hides. Zero is none.
type effects struct{ selects, hides int64 }

// or returns the effects with those of other where there are none.
func (e effects) or(other effects) effects {
	if e.selects == 0 {
		e.selects = other.selects
	}
	if e.hides == 0 {
		e.hides = other.hides
	}
	return e
}

// readRulebook reads the user's rules for a group.
func readRulebook(ctx context.Context, db *userdb.DB, group string) (*rulebook, error) {
	rules, err := db.Rules(ctx)
	if err != nil {
		return nil, err
	}
	own, err := db.OwnPosts(ctx)
	if err != nil {
		return nil, err
	}
	book := &rulebook{threads: map[string]effects{}, subjects: map[string]effects{}, authors: map[string]effects{}, own: own}
	now := time.Now()
	matches := make(map[string]bool) // By pattern. Many rules share one.
	for _, rule := range rules {
		if rule.Expired(now) {
			continue
		}
		match, known := matches[rule.Groups]
		if !known {
			pattern, err := groups.Compile(rule.Groups)
			if err != nil {
				return nil, err
			}
			match = pattern.Match(group)
			matches[rule.Groups] = match
		}
		if !match {
			continue
		}
		added := effects{selects: rule.ID}
		if rule.Effect == userdb.Hide {
			added = effects{hides: rule.ID}
		}
		switch rule.Field {
		case userdb.ByThread:
			book.threads[rule.Value] = book.threads[rule.Value].or(added)
		case userdb.BySubject:
			key := subjectKey(rule.Value)
			book.subjects[key] = book.subjects[key].or(added)
		case userdb.ByAuthor:
			key := authorKey(rule.Value)
			book.authors[key] = book.authors[key].or(added)
		}
	}
	return book, nil
}

// ofThread returns the effects of the rules for a thread. Root alone would
// not do: a forged list of references can put an invented article above the
// real beginning. So the first article given counts too, or what it names as
// its beginning itself.
func (b *rulebook) ofThread(thread threads.Thread, first *menuRow) effects {
	found := b.threads[thread.Root].or(b.threads[first.MessageID])
	if len(first.References) > 0 {
		found = found.or(b.threads[first.References[0]])
	}
	for _, root := range thread.Joined {
		found = found.or(b.threads[root])
	}
	return found
}

// reason says what selected or hid an article.
type reason struct {
	// Rule is the ID of the rule.
	Rule int64 `json:"rule,omitempty"`
	// AnswersOwn says that the article answers a post of the user, which
	// selects it without a rule.
	AnswersOwn bool `json:"answersOwn,omitempty"`
}

// judge returns the state of an article and whether it is hidden, with the
// reason if that comes from a rule. state is what the user's marks say.
// Selecting beats hiding, so that a broad rule that hides can have
// exceptions; and what the user did to the article himself beats both. Only
// an author the user has hidden is not selected for answering him.
func (b *rulebook) judge(row *menuRow, ofThread effects, state string) (newState string, hidden bool, why *reason) {
	if state == "selected" || state == "later" {
		return state, false, nil
	}
	ofAuthor := b.authors[row.AuthorKey]
	found := ofThread.or(b.subjects[row.SubjectKey]).or(ofAuthor)
	answersOwn := len(row.References) > 0 && b.own[row.References[len(row.References)-1]] && !b.own[row.MessageID]
	switch {
	case found.selects != 0 || answersOwn && ofAuthor.hides == 0:
		if state == "read" {
			return state, false, nil
		}
		return "selected", false, &reason{Rule: found.selects, AnswersOwn: answersOwn}
	case found.hides != 0:
		return state, true, &reason{Rule: found.hides}
	}
	return state, false, nil
}

// noteTime is the most time that a note of a post in the user's database
// takes, also while gonn stops. Its poster waits.
const noteTime = 5 * time.Second

// noteOwnPosts keeps the Message-IDs of what an account posts over any
// interface, so that menus can find the replies. An account that never logged
// in here has no database, and gets none for this.
func noteOwnPosts(readers *reader.Service, users *userdb.Set) {
	readers.NotePosts(func(ctx context.Context, accountID, messageID string) {
		ctx, cancel := context.WithTimeout(ctx, noteTime)
		defer cancel()
		// Without a note only the selection of replies is missing, and
		// userdb has logged what the operator can repair.
		if db, err := users.BorrowExisting(ctx, accountID); err == nil {
			defer db.Return()
			_ = db.AddOwnPost(ctx, messageID)
		}
	})
}
