package spamfilter

import (
	"cmp"
	"net/textproto"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"gonn/internal/articletext"
	"gonn/internal/metadata"
	"gonn/internal/spamrules"
)

// maxField is how much of a header field the rules see, in bytes, before it is
// decoded.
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
// the article, and counts them.
func (f *Filter) findRules(s *subject) (hits []Hit, accepted string) {
	rules := f.rules.Load()
	if rules.Len() == 0 {
		return nil, ""
	}
	found := rules.Search(spamrules.Article{Groups: s.Parsed.Newsgroups, Arrived: s.Arrived, Text: s.ruleText})
	if found.Cut {
		f.rulesCut.Add(1)
	}
	for _, place := range found.Rules {
		counted := rules.hits[place]
		counted.count.Add(1)
		counted.last.Store(s.Arrived.UnixNano())
		s.onUndo(func() { counted.count.Add(-1) })
		rule := rules.At(place)
		if found.Accepted {
			return nil, rule.Name
		}
		action := Report
		if rule.Action == spamrules.Drop {
			action = Drop
		}
		hits = append(hits, Hit{Check: ByRule, Rule: rule.Name, Action: action})
	}
	return hits, ""
}

// ruleText returns a field of the article for the rules.
func (s *subject) ruleText(field spamrules.Field) string {
	switch field {
	case spamrules.From, spamrules.Subject, spamrules.Path:
		return headerText(s.Parsed.Headers, string(field))
	case spamrules.Host:
		account, host := postedFrom(s.Parsed.Headers)
		return clean(strings.Trim(account+"\n"+host, "\n"), maxField)
	case spamrules.Body:
		return joinTexts(s.parts())
	case spamrules.URL:
		return links(joinTexts(s.parts()))
	}
	return ""
}

// headerText returns the decoded value of a header field.
func headerText(headers textproto.MIMEHeader, name string) string {
	value := headers.Get(name)
	value = value[:min(len(value), maxField)]
	if !strings.Contains(value, "=?") && !strings.ContainsFunc(value, func(r rune) bool { return r < ' ' || r > '~' }) {
		return value
	}
	return articletext.DecodeField(name, []byte(value))
}

// joinTexts returns the texts of a decoded body, up to the limit of the rules.
func joinTexts(parts []articletext.Part) string {
	var out strings.Builder
	var add func([]articletext.Part)
	add = func(parts []articletext.Part) {
		for _, part := range parts {
			if part.Text != "" && out.Len() < spamrules.MaxText {
				if out.Len() > 0 {
					out.WriteByte('\n')
				}
				out.WriteString(part.Text[:min(len(part.Text), spamrules.MaxText)])
			}
			add(part.Parts)
		}
	}
	add(parts)
	return clean(out.String(), spamrules.MaxText)
}

// clean cuts a text to size, and makes it valid.
func clean(text string, size int) string {
	if len(text) > size {
		text = text[:size]
	}
	if utf8.ValidString(text) {
		return text
	}
	return strings.ToValidUTF8(text, "")
}

// links returns the addresses of pages in a text, one on a line. An address begins
// with http://, https:// or www., and ends at a blank, a quote or an angle
// bracket. A link in HTML is in the decoded text too.
func links(text string) string {
	var out strings.Builder
	for word := range strings.FieldsFuncSeq(text, func(r rune) bool {
		return r <= ' ' || r == '<' || r == '>' || r == '"' || r == '\u00A0' || r == '\u3000'
	}) {
		start := linkStart(word)
		if start < 0 {
			continue
		}
		if word = strings.TrimRight(word[start:], ".,;:!?)]}'*_"); out.Len() > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(word)
	}
	return out.String()
}

// linkStart returns where an address begins in a word, or -1.
func linkStart(word string) int {
	for i := range len(word) {
		switch word[i] {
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

// hasPrefix is strings.HasPrefix for ASCII without case.
func hasPrefix(text, prefix string) bool {
	return len(text) >= len(prefix) && strings.EqualFold(text[:len(prefix)], prefix)
}

// postedFrom returns the account and the host that the injecting site names for
// the poster, in Injection-Info (RFC 5536 section 3.2.8) or, as old servers do, in
// NNTP-Posting-Host. Each is empty if it is not named.
func postedFrom(headers textproto.MIMEHeader) (account, host string) {
	info := headers.Get("Injection-Info")
	info = info[:min(len(info), maxField)]
	for first := true; info != ""; first = false {
		var parameter string
		parameter, info = cutParameter(info)
		if first {
			continue // The name of the site.
		}
		name, value, _ := strings.Cut(parameter, "=")
		value = strings.TrimSpace(value)
		if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
			value = value[1 : len(value)-1]
		}
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "posting-account":
			account = value
		case "posting-host":
			host = value
		}
	}
	if account == "" && host == "" {
		host = strings.TrimSpace(headers.Get("Nntp-Posting-Host"))
	}
	return account, host
}

// cutParameter cuts a header field at the first semicolon that is not in quotes.
func cutParameter(field string) (parameter, rest string) {
	quoted := false
	for i := 0; i < len(field); i++ {
		switch c := field[i]; {
		case c == '\\' && quoted:
			i++
		case c == '"':
			quoted = !quoted
		case c == ';' && !quoted:
			return field[:i], field[i+1:]
		}
	}
	return field, ""
}
