package spamrules

import (
	"regexp/syntax"
	"slices"
	"strings"
	"unicode"
)

const (
	// gramSize is the length of the shortest literal in bytes that is looked for.
	gramSize = 3
	// maxCross is how many literals a sequence is multiplied out to, as with
	// v[i1!]agr[a4], and maxChoice how many a choice such as (a|b|c) has.
	maxCross  = 64
	maxChoice = 256
	// maxClass is the size of a character class that is taken apart.
	maxClass = 16
)

// need is what a part of a pattern needs in a text. All literals are folded.
type need struct {
	// exact has all texts that the part fits, or is nil if they are not known
	// or too many.
	exact []string
	// whole says that the part fits wherever one of exact is: it looks at
	// nothing around it, and at no case.
	whole bool
	// some has literals of which a text needs one, or is nil. It is for parts
	// without exact.
	some []string
}

// literalsOf returns literals of which every text that fits the pattern has one,
// or nil if the pattern has none that are long enough. exact says that each text
// with one of them fits.
func literalsOf(pattern *syntax.Regexp) (literals []string, exact bool) {
	need := needOf(pattern)
	literals = need.literals()
	return literals, literals != nil && need.exact != nil && need.whole
}

// literals returns the texts of which one is needed, if they are long enough.
func (n need) literals() []string {
	if n.exact == nil {
		return n.some
	}
	if shortest(n.exact) < gramSize {
		return nil
	}
	return n.exact
}

// needOf works out what a simplified pattern needs.
func needOf(re *syntax.Regexp) need {
	switch re.Op {
	case syntax.OpLiteral:
		var text strings.Builder
		whole := true
		for _, r := range re.Rune {
			text.WriteRune(foldRune(r))
			whole = whole && (re.Flags&syntax.FoldCase != 0 || unicode.SimpleFold(r) == r)
		}
		return need{exact: []string{text.String()}, whole: whole}
	case syntax.OpCharClass:
		return needOfClass(re.Rune)
	case syntax.OpEmptyMatch:
		return need{exact: []string{""}, whole: true}
	case syntax.OpBeginLine, syntax.OpEndLine, syntax.OpBeginText, syntax.OpEndText, syntax.OpWordBoundary, syntax.OpNoWordBoundary:
		return need{exact: []string{""}}
	case syntax.OpCapture:
		return needOf(re.Sub[0])
	case syntax.OpQuest:
		if sub := needOf(re.Sub[0]); sub.exact != nil && !slices.Contains(sub.exact, "") {
			return need{exact: append(slices.Clone(sub.exact), ""), whole: sub.whole}
		}
	case syntax.OpPlus:
		return need{some: needOf(re.Sub[0]).literals()}
	case syntax.OpConcat:
		return needOfSequence(re.Sub)
	case syntax.OpAlternate:
		return needOfChoice(re.Sub)
	}
	return need{}
}

// needOfClass takes a small class apart. ranges has the first and the last
// character of each range.
func needOfClass(ranges []rune) need {
	size := 0
	for i := 0; i < len(ranges); i += 2 {
		if size += int(ranges[i+1]-ranges[i]) + 1; size > maxClass {
			return need{}
		}
	}
	has := func(r rune) bool {
		for i := 0; i < len(ranges); i += 2 {
			if ranges[i] <= r && r <= ranges[i+1] {
				return true
			}
		}
		return false
	}
	n := need{whole: true}
	for i := 0; i < len(ranges); i += 2 {
		for r := ranges[i]; r <= ranges[i+1]; r++ {
			for other := unicode.SimpleFold(r); other != r; other = unicode.SimpleFold(other) {
				n.whole = n.whole && has(other)
			}
			if text := string(foldRune(r)); !slices.Contains(n.exact, text) {
				n.exact = append(n.exact, text)
			}
		}
	}
	return n
}

// needOfSequence multiplies the texts of parts that follow each other out, as
// long as they are few, and keeps the best literals.
func needOfSequence(parts []*syntax.Regexp) need {
	current, whole, all := []string{""}, true, true
	var best []string
	consider := func(literals []string) {
		if shortest(literals) >= gramSize && (best == nil || worth(literals) > worth(best)) {
			best = literals
		}
	}
	for _, part := range parts {
		n := needOf(part)
		whole = whole && n.whole
		if n.exact != nil && len(current)*len(n.exact) <= maxCross {
			next := make([]string, 0, len(current)*len(n.exact))
			for _, before := range current {
				for _, text := range n.exact {
					next = append(next, before+text)
				}
			}
			current = next
			continue
		}
		all = false
		consider(current)
		if current = n.exact; n.exact == nil {
			consider(n.some)
			current = []string{""}
		}
	}
	if all {
		return need{exact: current, whole: whole}
	}
	consider(current)
	return need{some: best}
}

// needOfChoice joins the literals of the parts. Each part has to have some.
func needOfChoice(parts []*syntax.Regexp) need {
	exact, whole := []string{}, true
	some := []string{}
	for _, part := range parts {
		n := needOf(part)
		whole = whole && n.whole
		if n.exact == nil || exact == nil {
			exact = nil
		} else {
			exact = append(exact, n.exact...)
		}
		if literals := n.literals(); literals == nil || some == nil {
			some = nil
		} else {
			some = append(some, literals...)
		}
	}
	if exact != nil && len(exact) <= maxChoice {
		return need{exact: exact, whole: whole}
	}
	if len(some) > maxChoice {
		some = nil
	}
	return need{some: some}
}

// shortest returns the length of the shortest text, or 0 if there is none.
func shortest(texts []string) int {
	size := 0
	for i, text := range texts {
		if i == 0 || len(text) < size {
			size = len(text)
		}
	}
	return size
}

// worth says how well literals tell articles apart. A longer one is rarer, but the
// beginning of an address is in most articles.
func worth(texts []string) int {
	rest := make([]string, len(texts))
	for i, text := range texts {
		for _, common := range []string{"http", "s", "://", "www."} {
			text = strings.TrimPrefix(text, common)
		}
		rest[i] = text
	}
	return shortest(rest)
}

// index finds literals in a text, in one pass.
type index struct {
	// seen has a bit for the hash of each gram in table. It is small enough to
	// stay in the fastest cache.
	seen [1 << 16 / 64]uint64
	// table has the literals by one of their grams: gramSize bytes in a row.
	table map[uint32][]entry
}

// entry is a literal of the rule at place rule. The gram is at offset in it.
type entry struct {
	literal string
	offset  int
	rule    int
}

func hashGram(gram uint32) uint32 { return gram * 0x9E3779B1 >> 16 }

func gramAt(text string, at int) uint32 {
	return uint32(text[at])<<16 | uint32(text[at+1])<<8 | uint32(text[at+2])
}

// add puts a literal of a rule in, under the gram that the fewest others have. So
// a thousand addresses that begin alike are not compared one by one.
func (x *index) add(rule int, literal string) {
	offset := 0
	for at := 1; at+gramSize <= len(literal); at++ {
		if len(x.table[gramAt(literal, at)]) < len(x.table[gramAt(literal, offset)]) {
			offset = at
		}
	}
	gram := gramAt(literal, offset)
	x.table[gram] = append(x.table[gram], entry{literal, offset, rule})
	hash := hashGram(gram)
	x.seen[hash>>6] |= 1 << (hash & 63)
}

// scan adds the rules that have a literal in a folded text to found.
func (x *index) scan(text []byte, found *ruleSet) {
	var gram uint32
	for i, c := range text {
		gram = (gram<<8 | uint32(c)) & 0xFFFFFF
		hash := hashGram(gram)
		if x.seen[hash>>6]>>(hash&63)&1 == 0 || i < gramSize-1 {
			continue
		}
		for _, entry := range x.table[gram] {
			start := i - (gramSize - 1) - entry.offset
			if start >= 0 && !found.has(entry.rule) && len(text)-start >= len(entry.literal) &&
				string(text[start:start+len(entry.literal)]) == entry.literal {
				found.add(entry.rule)
			}
		}
	}
}
