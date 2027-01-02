// Package spamfilter looks for spam in parsed articles. It says what each check
// found and whether the article is to be dropped. It knows nothing of sessions,
// stores or commands: admission calls it, and does what it says.
//
// # Checks
//
// An article goes through all checks that are on, so that the operator sees
// every reason. Each check is a function in the table checks, and gets the
// article as a subject. What several checks need, such as the decoded body, is a
// method of subject that works it out once, and only if it is asked.
//
// # Rules
//
// The rules of the operator (package spamrules) come first. An article that an
// accept rule fits is let through: no check sees it, and it does not count. The
// hits of the other rules are added to those of the checks.
//
// # Calls
//
// Check is called from many goroutines, for each article of a peer and each post
// of a reader, with no lock held. A check that has a state has a lock of its own,
// holds it for a moment, and releases it with defer: a panic must not leave it
// locked. The caller recovers from a panic, and accepts the article.
//
// A check that counts does so at once, in Check, so that the copies of a flood
// that arrive together see each other. If the article is not decided on after all,
// because it is deferred and will come again, the caller says so with Undo.
//
// Look says what Check would say, and counts nothing. Try says whether
// other rules would find anything.
//
// # Counts
//
// The checks body, sender and host count the articles that have something in
// common, in a table of fixed size each. A count starts again when its key was
// quiet for a while. For body that goes by the arrival. For sender and host it
// goes by the dates of the articles, so a peer that delivers a backlog of many
// days at once does not look like a flood.
//
// Articles come out of order, and from several peers. So a key has not one count,
// but one for each of up to three runs: a run is a row of dates without a gap of
// more than the quiet time, and an article counts in the run that its date falls
// into or extends. If it closes the gap between two runs, they become one. For a
// fourth run, the one with the lowest count goes. So a backlog and the articles of
// today do not disturb each other, and a flood is found in whatever order it
// comes.
//
// Keys are hashes with a secret of the site. Save writes what has changed, one
// small part of a table after the other, and Open reads it: a crash loses what
// was counted since.
//
// # Posts
//
// A post of a reader of this site (Article.Own) goes through the rules and the
// checks body and binary only. Readers have limits of their own for crossposts and
// for the number of posts. A post that is to be dropped is refused, so it never
// existed: Check does not count it, or a reader who tries again would keep the
// count up. The hits of the rules stay, since they are for the operator.
package spamfilter

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/isotopp/gonn/internal/article"
	"github.com/isotopp/gonn/internal/groups"
)

// Article is an article to look at.
type Article struct {
	// Parsed has its date in PostedAt.
	Parsed article.Parsed
	// Raw is the whole article. It is only read, and not kept.
	Raw     []byte
	Arrived time.Time
	// Moderated says that it names carried groups and that all of them are
	// moderated.
	Moderated bool
	// ReportOnly turns every drop into a report.
	ReportOnly bool
	// Own says that it is a post of a reader of this site.
	Own bool
}

// Hit is what a check or a rule found.
type Hit struct {
	// Check is ByRule for a hit of a rule of the operator.
	Check Check
	// Rule is the name of the rule, or empty.
	Rule string
	// Count is above Limit. Both are 0 if the check has nothing to count.
	Count, Limit int
	// Key stands for what the check has counted, such as the text for body. It is a
	// keyed hash, and the same for all articles that count together. It is empty if
	// Count is no count of articles.
	Key string
	// Action is what the hit does to the article: Report or Drop.
	Action Mode
}

// Verdict is what the filter says about an article. The zero Verdict is that of
// an article without a hit.
type Verdict struct {
	Hits []Hit
	// Drop says that the article is to be dropped.
	Drop bool
	// AcceptedBy is the name of the rule that let the article through, or empty.
	// Such an article has no hits, and no check has seen it.
	AcceptedBy string
	// Exempt says that the settings leave the article out, so nothing has seen it.
	Exempt bool
	undo   []func()
}

// Spared returns the verdict for an article that is not dropped, whatever the
// checks say: every drop is a report.
func (v Verdict) Spared() Verdict {
	v.Hits = slices.Clone(v.Hits)
	for i := range v.Hits {
		v.Hits[i].Action = Report
	}
	v.Drop = false
	return v
}

// Filter runs the checks of a site.
type Filter struct {
	checks  []check
	current atomic.Pointer[compiled]
	rules   atomic.Pointer[countedRules]
	// rulesCut counts the articles that were not tried against all rules.
	rulesCut atomic.Int64

	// key is the secret in the keys of the tables.
	key                []byte
	body, sender, host *table
	// store is nil if nothing is saved, and saving lets one Save run at a time.
	store  Store
	saving sync.Mutex
}

// compiled are settings made ready for the checks. They do not change.
type compiled struct {
	Settings
	modes        map[Check]Mode
	binaryGroups groups.Policy
}

// New makes a filter with valid settings (Settings.Validate) that saves nothing.
func New(settings Settings) *Filter {
	f := &Filter{
		checks: checks, key: newSecret(),
		body: newTable(bodyQuiet, bodyQuiet), sender: newTable(senderQuiet, keepRuns), host: newTable(hostQuiet, keepRuns),
	}
	f.rules.Store(new(countedRules))
	f.Publish(settings)
	return f
}

// Publish replaces the settings, which must be valid, for the articles that come
// from now on.
func (f *Filter) Publish(settings Settings) {
	next := &compiled{Settings: settings, modes: make(map[Check]Mode)}
	for _, check := range settings.Checks() {
		next.modes[check.Check] = check.Mode
	}
	next.binaryGroups, _ = groups.Compile(settings.BinaryGroups)
	f.current.Store(next)
}

// exempts reports whether the settings leave an article out.
func (c *compiled) exempts(candidate Article) bool {
	return c.ExemptModerated && candidate.Moderated
}

// check is one check.
type check struct {
	name Check
	find func(*subject) finding
}

// finding is what a check found. The count and the limit are 0 if there is nothing
// to count.
type finding struct {
	count, limit int
	hit          bool
}

// counted is a finding that is a hit above the limit.
func counted(count, limit int) finding { return finding{count, limit, count > limit} }

// checks has a function for each entry of Settings.Checks, in the same order.
var checks = []check{
	{Crosspost, findCrosspost},
	{Binary, findBinary},
	{Body, findBody},
	{Sender, findSender},
	{Host, findHost},
}

// subject is an article on its way through the checks. Each one uses the memory of an
// earlier one, or the texts would be most of the garbage of the daemon.
type subject struct {
	Article
	filter   *Filter
	settings *compiled
	undo     []func()
	// looking has the checks and rules count nothing.
	looking bool
	// repeated is the key that the current check has counted, or zero.
	repeated key
	// texts and otherTexts are what text returns, once decoded is true.
	texts      []byte
	otherTexts int
	decoded    bool
	// fields has the other texts that the rules search.
	fields []byte
	// scan is what binary returns, once scanned is true.
	scan    finding
	scanned bool
	// bodyLines is what lines returns, once counted is true.
	bodyLines int
	counted   bool
}

var subjects = sync.Pool{New: func() any { return new(subject) }}

func newSubject(f *Filter, settings *compiled, candidate Article, looking bool) *subject {
	s := subjects.Get().(*subject)
	s.Article, s.filter, s.settings, s.looking = candidate, f, settings, looking
	return s
}

// release ends the use of a subject and of its texts.
func (s *subject) release() {
	*s = subject{texts: s.texts[:0], fields: s.fields[:0]}
	subjects.Put(s)
}

// onUndo has Undo call undo for this article.
func (s *subject) onUndo(undo func()) {
	s.undo = append(s.undo, undo)
}

// Check looks at an article and counts it.
func (f *Filter) Check(candidate Article) Verdict {
	return f.check(candidate, false)
}

// Look returns what Check would say about an article now, and changes nothing. If
// the article was counted before, it is one of those that it is compared with.
func (f *Filter) Look(candidate Article) Verdict {
	return f.check(candidate, true)
}

func (f *Filter) check(candidate Article, looking bool) Verdict {
	settings := f.current.Load()
	if settings.exempts(candidate) {
		return Verdict{Exempt: true}
	}
	s := newSubject(f, settings, candidate, looking)
	defer s.release()
	ruled, accepted := f.findRules(s)
	if accepted != "" {
		return Verdict{AcceptedBy: accepted, undo: s.undo}
	}
	byRules := len(s.undo)
	var verdict Verdict
	for _, check := range f.checks {
		mode := settings.modes[check.name]
		if mode == Off || candidate.Own && !forPosts(check.name) {
			continue
		}
		s.repeated = key{}
		if found := check.find(s); found.hit {
			hit := Hit{Check: check.name, Count: found.count, Limit: found.limit, Action: mode}
			if s.repeated != (key{}) {
				hit.Key = string(s.repeated[:])
			}
			verdict.Hits = append(verdict.Hits, hit)
			verdict.Drop = verdict.Drop || mode == Drop
		}
	}
	for _, hit := range ruled {
		verdict.Hits = append(verdict.Hits, hit)
		verdict.Drop = verdict.Drop || hit.Action == Drop
	}
	if candidate.Own && verdict.Drop {
		for _, undo := range s.undo[byRules:] {
			undo()
		}
		s.undo = s.undo[:byRules]
	}
	verdict.undo = s.undo
	if candidate.ReportOnly {
		return verdict.Spared()
	}
	return verdict
}

// forPosts reports whether a check looks at the posts of our readers.
func forPosts(check Check) bool { return check == Body || check == Binary }

// Undo takes the article of a verdict out of the counts. The caller calls it once
// if the article was not decided on and may come again.
func (f *Filter) Undo(verdict Verdict) {
	for _, undo := range verdict.undo {
		undo()
	}
}

// findCrosspost counts all groups in Newsgroups, also if Followup-To names one.
func findCrosspost(s *subject) finding {
	return counted(len(s.Parsed.Newsgroups), s.settings.CrosspostLimit)
}
