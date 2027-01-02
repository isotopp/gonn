package spamrules

import (
	"math/bits"
	"strings"
	"sync"
	"time"

	"github.com/isotopp/gonn/internal/groups"
)

const (
	// MaxText is how much of a field is searched, in bytes. The caller cuts it.
	MaxText = 64 << 10
	// maxWork limits the work on one article: the bytes of each text, times the
	// size of each pattern that is tried on it. It allows the largest pattern on
	// the longest text, so a rule alone always gets its turn.
	maxWork = MaxText * maxProgram
	// maxGroupWork limits the search for the rules that are for the groups of an
	// article: the groups that it names, times the parts of each group pattern. An
	// article can name some 20,000 groups. It is apart from maxWork, so that such
	// an article does not get past the rules for all groups.
	maxGroupWork = 4 << 20
)

// Article is what the rules look at.
type Article struct {
	// Groups are all groups that it names.
	Groups  []string
	Arrived time.Time
	// Text returns a field: decoded, valid UTF-8, at most MaxText bytes, and
	// empty if the article does not have it. It is called at most once for each
	// field, and only if a rule needs that. The texts have to stay as they are
	// until the search ends.
	Text func(Field) []byte
}

// Found are the rules that an article fits.
type Found struct {
	// Rules has their places, in the order of the file. An accept rule is alone:
	// the search ends with it.
	Rules    []int
	Accepted bool
	// Cut says that the article reached a limit for the work on it, so some rules
	// were not tried: those that cost more than what was left, or, if it names very
	// many groups, those with a group pattern.
	Cut bool
	// AcceptCut says that an accept rule is among those that cost too much.
	AcceptCut bool
}

// search is the rules made ready for a search.
type search struct {
	fields []fieldRules
	accept ruleSet
	// scopes are the group patterns of the rules, each one once.
	scopes []scope
}

// scope is a group pattern with the number of its parts.
type scope struct {
	groups groups.Policy
	parts  int
}

// fieldRules are the rules for one field.
type fieldRules struct {
	field Field
	rules []int
	index index
	// always has the rules without literals.
	always ruleSet
}

func newSearch(rules []*rule) search {
	var s search
	scopes := map[string]int{}
	for _, rule := range rules {
		place, found := scopes[rule.Groups]
		if !found && rule.Groups != "" {
			place = len(s.scopes)
			scopes[rule.Groups] = place
			s.scopes = append(s.scopes, scope{rule.groups, 1 + strings.Count(rule.Groups, ",")})
		}
		rule.scope = place
	}
	for _, field := range fields {
		of := fieldRules{field: field, index: index{table: map[uint32][]entry{}}}
		for place, rule := range rules {
			if rule.Field != field {
				continue
			}
			of.rules = append(of.rules, place)
			rule.fieldAt = len(s.fields)
			if rule.Action == Accept {
				s.accept.add(place)
			}
			if rule.literals == nil {
				of.always.add(place)
			}
			for _, literal := range rule.literals {
				of.index.add(place, literal)
			}
		}
		if len(of.rules) > 0 {
			s.fields = append(s.fields, of)
		}
	}
	return s
}

// foldBuffers has the memory for folded texts. The search runs for each article that
// comes in, and would leave a copy of each text to the garbage collector.
var foldBuffers = sync.Pool{New: func() any { return new([]byte) }}

// Search finds the rules that an article fits. It can be called from many
// goroutines.
func (r Rules) Search(article Article) Found {
	var candidates ruleSet
	// texts are at the places of their fields in r.fields.
	var texts [maxFields][]byte
	some := false
	isFor := scoping{article: article, scopes: r.scopes, left: maxGroupWork}
	for i := range r.fields {
		of := &r.fields[i]
		if !r.anyFor(of.rules, &isFor) {
			continue
		}
		text := article.Text(of.field)
		if len(text) == 0 {
			continue
		}
		texts[i], some = text, true
		candidates.join(&of.always)
		if len(of.index.table) > 0 {
			buffer := foldBuffers.Get().(*[]byte)
			*buffer = appendFolded((*buffer)[:0], text)
			of.index.scan(*buffer, &candidates)
			foldBuffers.Put(buffer)
		}
	}
	var found Found
	if !some {
		found.Cut = isFor.cut
		return found
	}
	left := maxWork
	fits := func(place int) bool {
		rule := r.rules[place]
		if !isFor.rule(rule) {
			return false
		}
		if rule.exact {
			return true
		}
		text := texts[rule.fieldAt]
		work := len(text) * rule.size
		if work > left {
			found.Cut = true // A rule behind this one may still fit.
			return false
		}
		left -= work
		return rule.pattern.Match(text)
	}
	for place := range candidates.places() {
		if r.accept.has(place) && fits(place) {
			return Found{Rules: []int{place}, Accepted: true, Cut: found.Cut || isFor.cut}
		}
	}
	found.AcceptCut = found.Cut
	for place := range candidates.places() {
		if !r.accept.has(place) && fits(place) {
			found.Rules = append(found.Rules, place)
		}
	}
	found.Cut = found.Cut || isFor.cut
	return found
}

// anyFor reports whether one of the rules is for the article.
func (r Rules) anyFor(places []int, isFor *scoping) bool {
	for _, place := range places {
		if isFor.rule(r.rules[place]) {
			return true
		}
	}
	return false
}

// scoping finds out which rules are for an article. It looks at each group pattern
// once, and only if a rule needs it.
type scoping struct {
	article Article
	scopes  []scope
	// known has the places of the scopes that were looked at, and fits those of
	// them that select a group of the article.
	known, fits ruleSet
	// left is the work that is left of maxGroupWork. cut says that it did not last.
	left int
	cut  bool
}

// rule reports whether a rule works at the time and for the groups of the article.
func (s *scoping) rule(rule *rule) bool {
	if rule.over(s.article.Arrived) {
		return false
	}
	if rule.Groups == "" {
		return true
	}
	if !s.known.has(rule.scope) {
		s.known.add(rule.scope)
		scope := &s.scopes[rule.scope]
		if work := len(s.article.Groups) * scope.parts; work > s.left {
			s.cut = true
		} else {
			s.left -= work
			if scope.groups.MatchAny(s.article.Groups) {
				s.fits.add(rule.scope)
			}
		}
	}
	return s.fits.has(rule.scope)
}

// ruleSet is a set of places of rules, or of scopes, which are no more.
type ruleSet [(MaxRules + 63) / 64]uint64

func (s *ruleSet) add(place int)      { s[place/64] |= 1 << (place % 64) }
func (s *ruleSet) has(place int) bool { return s[place/64]>>(place%64)&1 != 0 }

func (s *ruleSet) join(other *ruleSet) {
	for i := range s {
		s[i] |= other[i]
	}
}

// places goes through the set, the lowest place first.
func (s *ruleSet) places() func(yield func(int) bool) {
	return func(yield func(int) bool) {
		for i, word := range s {
			for ; word != 0; word &= word - 1 {
				if !yield(i*64 + bits.TrailingZeros64(word)) {
					return
				}
			}
		}
	}
}
