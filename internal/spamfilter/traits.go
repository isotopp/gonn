package spamfilter

import (
	"bytes"
	"slices"
	"strings"

	"github.com/isotopp/gonn/internal/articletext"
	"github.com/isotopp/gonn/internal/spamrules"
)

// Trait is something in an article by which a rule finds others like it.
type Trait struct {
	Kind TraitKind
	// Text is what the article has, as the rules see it.
	Text string
	// Field and Pattern are for a rule that means exactly this text.
	Field   spamrules.Field
	Pattern string
}

// TraitKind says what a Trait is.
type TraitKind string

const (
	// SenderAddress is the address in From, and SenderField all of the field.
	SenderAddress TraitKind = "address"
	SenderField   TraitKind = "sender"
	SubjectField  TraitKind = "subject"
	// Link is an address in the text.
	Link TraitKind = "link"
	// PostingAccount and PostingHost are what the injecting site says of the author.
	PostingAccount TraitKind = "account"
	PostingHost    TraitKind = "host"
)

// maxLinks is how many different addresses in the text become a Trait.
const maxLinks = 20

// Traits returns what a rule could go by to find articles like this one. Each pattern
// was tried on the article with the search that the rules in use have, so one that
// does not fit, or that no rule may have since it is too long, is left out. It changes
// nothing.
func (f *Filter) Traits(candidate Article) []Trait {
	s := newSubject(f, f.current.Load(), candidate, true)
	defer s.release()
	var traits []Trait
	add := func(kind TraitKind, field spamrules.Field, text, pattern string) {
		if text == "" {
			return
		}
		rules, err := spamrules.Alone(spamrules.Rule{Field: field, Pattern: pattern})
		if err == nil && len(s.search(rules).Rules) > 0 {
			traits = append(traits, Trait{Kind: kind, Text: text, Field: field, Pattern: pattern})
		}
	}
	whole := func(kind TraitKind, field spamrules.Field, text string) {
		add(kind, field, text, spamrules.LiteralLine(text))
	}

	// The address is that of the raw field, since an encoded name can look like one. In
	// its brackets it is no part of a longer address.
	raw := s.Parsed.Headers.Get("From")
	if name, address := articletext.SplitAuthor(raw); name != "" && address != "" {
		add(SenderAddress, spamrules.From, address, spamrules.Literal("<"+address+">"))
	}
	whole(SenderField, spamrules.From, string(s.ruleText(spamrules.From)))
	whole(SubjectField, spamrules.Subject, string(s.ruleText(spamrules.Subject)))
	var links []string
	for link := range bytes.SplitSeq(s.ruleText(spamrules.URL), []byte("\n")) {
		if len(links) == maxLinks {
			break
		}
		if text := string(link); text != "" && !slices.Contains(links, text) {
			links = append(links, text)
		}
	}
	for _, link := range links {
		whole(Link, spamrules.URL, link)
	}
	account, host, _ := strings.Cut(string(s.ruleText(spamrules.Host)), "\n")
	if _, named, _ := injectionInfo(s.Parsed.Headers); named == "" {
		account, host = "", account
	}
	whole(PostingAccount, spamrules.Host, account)
	whole(PostingHost, spamrules.Host, host)
	return traits
}
