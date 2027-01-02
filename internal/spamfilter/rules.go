package spamfilter

import (
	"bytes"
	"cmp"
	"net/textproto"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/isotopp/gonn/internal/articletext"
	"github.com/isotopp/gonn/internal/metadata"
	"github.com/isotopp/gonn/internal/spamrules"
)

// maxField is how much of a header field the rules see, in bytes, before it is
// decoded. They also see the address of a longer From. Of Injection-Info it is how
// much they see of each parameter.
const maxField = 4 << 10

// countedRules are the rules in use, with the hits of each.
type countedRules struct {
	spamrules.Rules
	// hits are at the places of their rules.
	hits []*ruleHits
}

// ruleHits counts the hits of a rule. New rules in use take it over.
type ruleHits struct {
	count atomic.Int64
	// last is in Unix nanoseconds.
	last atomic.Int64
}

// PublishRules replaces the rules for the articles that come from now on. A rule
// keeps its hits if it has the same name as before and finds the same articles.
// The caller makes sure that calls of PublishRules and RestoreRuleHits do not
// run at the same time.
func (f *Filter) PublishRules(rules spamrules.Rules) {
	before := f.rules.Load()
	next := &countedRules{Rules: rules, hits: make([]*ruleHits, rules.Len())}
	for i := range next.hits {
		rule := rules.At(i)
		if place, found := before.Find(rule.Name); found && before.At(place).Finds() == rule.Finds() {
			next.hits[i] = before.hits[place]
		} else {
			next.hits[i] = new(ruleHits)
		}
	}
	f.rules.Store(next)
}

// RuleHits returns the hits of all rules that have any, by name.
func (f *Filter) RuleHits() []metadata.SpamRuleHits {
	rules := f.rules.Load()
	var list []metadata.SpamRuleHits
	for i, hits := range rules.hits {
		if count := hits.count.Load(); count > 0 {
			rule := rules.At(i)
			list = append(list, metadata.SpamRuleHits{Name: rule.Name, Finds: rule.Finds(), Hits: count, Last: time.Unix(0, hits.last.Load())})
		}
	}
	slices.SortFunc(list, func(a, b metadata.SpamRuleHits) int { return cmp.Compare(a.Name, b.Name) })
	return list
}

// RuleNames returns the names of all rules in use, in the order of the file.
func (f *Filter) RuleNames() []string {
	rules := f.rules.Load()
	list := make([]string, rules.Len())
	for i := range list {
		list[i] = rules.At(i).Name
	}
	return list
}

// TopRules returns the names of at most n rules in use: those with the most hits, and
// after them others by name.
func (f *Filter) TopRules(n int) []string {
	rules := f.rules.Load()
	hits := make(map[string]int64, rules.Len())
	list := make([]string, rules.Len())
	for i := range list {
		list[i] = rules.At(i).Name
		hits[list[i]] = rules.hits[i].count.Load()
	}
	slices.SortFunc(list, func(a, b string) int { return cmp.Or(cmp.Compare(hits[b], hits[a]), cmp.Compare(a, b)) })
	return list[:min(n, len(list))]
}

// RestoreRuleHits sets the hits of the rules to those of an earlier run. Those of
// a rule that is gone, or finds other articles now, are left out.
func (f *Filter) RestoreRuleHits(list []metadata.SpamRuleHits) {
	rules := f.rules.Load()
	for _, saved := range list {
		if place, found := rules.Find(saved.Name); found && rules.At(place).Finds() == saved.Finds {
			rules.hits[place].count.Store(saved.Hits)
			rules.hits[place].last.Store(saved.Last.UnixNano())
		}
	}
}

// RulesCut returns how many articles since the start were not tried against all
// rules, since that would have taken too long.
func (f *Filter) RulesCut() int64 { return f.rulesCut.Load() }

// findRules returns the hits of the rules, or the name of the rule that accepts
// the article, and counts them unless the filter only looks.
func (f *Filter) findRules(s *subject) (hits []Hit, accepted string) {
	rules := f.rules.Load()
	if rules.Len() == 0 {
		return nil, ""
	}
	found := s.search(rules.Rules)
	if found.Cut && !s.looking {
		f.rulesCut.Add(1)
	}
	for _, place := range found.Rules {
		if !s.looking {
			counted := rules.hits[place]
			counted.count.Add(1)
			counted.last.Store(s.Arrived.UnixNano())
			s.onUndo(func() { counted.count.Add(-1) })
		}
		rule := rules.At(place)
		if found.Accepted {
			return nil, rule.Name
		}
		action := Report
		// An accept rule that was not tried might have let the article through.
		if rule.Action == spamrules.Drop && !found.AcceptCut {
			action = Drop
		}
		hits = append(hits, Hit{Check: ByRule, Rule: rule.Name, Action: action})
	}
	return hits, ""
}

// Try reports whether one of these rules, in place of those in use, fits the
// article, whatever its action. It changes nothing. exempt says that Check leaves
// the article out, and so does Try.
func (f *Filter) Try(rules spamrules.Rules, candidate Article) (fits, exempt bool) {
	settings := f.current.Load()
	if settings.exempts(candidate) {
		return false, true
	}
	s := newSubject(f, settings, candidate, true)
	defer s.release()
	return len(s.search(rules).Rules) > 0, false
}

// Explain says why one rule (spamrules.Alone) fits the article, or does not. The text is
// a copy. Try would say that it fits if explained is Found and InGroups, and not exempt.
func (f *Filter) Explain(rules spamrules.Rules, candidate Article) (explained spamrules.Explained, exempt bool) {
	settings := f.current.Load()
	s := newSubject(f, settings, candidate, true)
	defer s.release()
	explained = rules.Explain(s.forRules())
	explained.Text = bytes.Clone(explained.Text)
	return explained, settings.exempts(candidate)
}

// search finds the rules that the article fits.
func (s *subject) search(rules spamrules.Rules) spamrules.Found {
	return rules.Search(s.forRules())
}

func (s *subject) forRules() spamrules.Article {
	return spamrules.Article{Groups: s.Parsed.Newsgroups, Arrived: s.Arrived, Text: s.ruleText}
}

// ruleText returns a field of the article for the rules. It stays as it is until the
// subject is released.
func (s *subject) ruleText(field spamrules.Field) []byte {
	start := len(s.fields)
	switch field {
	case spamrules.From:
		s.fields = append(s.fields, fromText(s.Parsed.Headers)...)
	case spamrules.Subject, spamrules.Path:
		s.fields = append(s.fields, headerText(s.Parsed.Headers, string(field))...)
	case spamrules.Host:
		_, account, host := injectionInfo(s.Parsed.Headers)
		if account == "" && host == "" {
			host = s.Parsed.Headers.Get("Nntp-Posting-Host")
			host = strings.TrimSpace(host[:min(len(host), maxField)])
		}
		s.fields = append(s.fields, strings.ToValidUTF8(strings.Trim(account+"\n"+host, "\n"), "")...)
	case spamrules.Body:
		texts, _ := s.text()
		return texts
	case spamrules.URL:
		texts, _ := s.text()
		s.fields = appendLinks(s.fields, texts)
	}
	return s.fields[start:]
}

// headerText returns the decoded value of a header field.
func headerText(headers textproto.MIMEHeader, name string) string {
	return decodedText(name, headers.Get(name))
}

// fromText returns the decoded From. If it is too long to be read whole, the address
// follows the part that is, unless it is in there.
func fromText(headers textproto.MIMEHeader) string {
	const name = "From"
	value := headers.Get(name)
	text := decodedText(name, value)
	if len(value) <= maxField {
		return text
	}
	_, address := articletext.SplitAuthor(value)
	if _, read := articletext.SplitAuthor(value[:maxField]); address == "" || read == address {
		return text
	}
	// Of an address that is too long itself, the end tells the site.
	return text + " " + decodedText(name, "<"+address[max(0, len(address)-maxField+2):]+">")
}

// decodedText returns the value of a header field, decoded and cut to maxField.
func decodedText(name, value string) string {
	value = value[:min(len(value), maxField)]
	if !strings.Contains(value, "=?") && !strings.ContainsFunc(value, func(r rune) bool { return r < ' ' || r > '~' }) {
		return value
	}
	return articletext.DecodeField(name, []byte(value))
}

// appendLinks appends the addresses of pages in a text, one on a line. An address
// begins with http://, https:// or www., and ends at a blank, a quote or an angle
// bracket. A link in HTML is in the decoded text too.
func appendLinks(out, text []byte) []byte {
	first := len(out)
	for word := range bytes.FieldsFuncSeq(text, func(r rune) bool {
		return r <= ' ' || r == '<' || r == '>' || r == '"' || r == '\u00A0' || r == '\u3000'
	}) {
		start := linkStart(word)
		if start < 0 {
			continue
		}
		if len(out) > first {
			out = append(out, '\n')
		}
		out = append(out, bytes.TrimRight(word[start:], ".,;:!?)]}'*_")...)
	}
	return out
}

// linkStart returns where an address begins in a word, or -1.
func linkStart(word []byte) int {
	for i, c := range word {
		switch c {
		case 'h', 'H':
			if hasPrefix(word[i:], "http://") || hasPrefix(word[i:], "https://") {
				return i
			}
		case 'w', 'W':
			if hasPrefix(word[i:], "www.") {
				return i
			}
		}
	}
	return -1
}

// hasPrefix is bytes.HasPrefix for ASCII without case.
func hasPrefix(text []byte, prefix string) bool {
	return len(text) >= len(prefix) && strings.EqualFold(string(text[:len(prefix)]), prefix)
}
