package spamrules

import (
	"math/bits"
	"time"
)

const (
	// MaxText is how much of a field is searched, in bytes. The caller cuts it.
	MaxText = 64 << 10
	// maxWork limits the work on one article: the bytes of each text, times the
	// size of each pattern that is tried on it. It allows the largest pattern on
	// the longest text, so a rule alone always gets its turn.
	maxWork = MaxText * maxProgram
)

// Article is what the rules look at.
type Article struct {
	// Groups are all groups that it names.
	Groups  []string
	Arrived time.Time
	// Text returns a field: decoded, valid UTF-8, at most MaxText bytes, and
	// empty if the article does not have it. It is called at most once for each
	// field, and only if a rule needs that.
	Text func(Field) string
}

// Found are the rules that an article fits.
type Found struct {
	// Rules has their places, in the order of the file. An accept rule is alone:
	// the search ends with it.
	Rules    []int
	Accepted bool
	// Cut says that the article reached the limit for the work on it, so rules
	// at the end of the file were not tried.
	Cut bool
}

// search is the rules made ready for a search.
type search struct {
	fields []fieldRules
	accept ruleSet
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
	for _, field := range fields {
		of := fieldRules{field: field, index: index{table: map[uint32][]entry{}}}
		for place, rule := range rules {
			if rule.Field != field {
				continue
			}
			of.rules = append(of.rules, place)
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

// Search finds the rules that an article fits. It can be called from many
// goroutines.
func (r Rules) Search(article Article) Found {
	var candidates ruleSet
	var texts map[Field]string
	for i := range r.fields {
		of := &r.fields[i]
		if !r.anyFor(of.rules, article) {
			continue
		}
		text := article.Text(of.field)
		if text == "" {
			continue
		}
		if texts == nil {
			texts = make(map[Field]string, len(fields))
		}
		texts[of.field] = text
		candidates.join(&of.always)
		if len(of.index.table) > 0 {
			of.index.scan(fold(text), &candidates)
		}
	}
	var found Found
	if texts == nil {
		return found
	}
	left := maxWork
	fits := func(place int) bool {
		rule := r.rules[place]
		if !rule.isFor(article) {
			return false
		}
		if rule.exact {
			return true
		}
		text := texts[rule.Field]
		if left -= len(text) * rule.size; left < 0 {
			found.Cut = true
			return false
		}
		return rule.pattern.MatchString(text)
	}
	for place := range candidates.places() {
		if r.accept.has(place) && fits(place) {
			return Found{Rules: []int{place}, Accepted: true, Cut: found.Cut}
		}
	}
	for place := range candidates.places() {
		if found.Cut {
			break
		}
		if !r.accept.has(place) && fits(place) {
			found.Rules = append(found.Rules, place)
		}
	}
	return found
}

// anyFor reports whether one of the rules is for the article.
func (r Rules) anyFor(places []int, article Article) bool {
	for _, place := range places {
		if r.rules[place].isFor(article) {
			return true
		}
	}
	return false
}

// isFor reports whether the rule works at the time and for the groups of an
// article.
func (r *rule) isFor(article Article) bool {
	return !r.over(article.Arrived) && (r.Groups == "" || r.groups.MatchAny(article.Groups))
}

// ruleSet is a set of places of rules.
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
