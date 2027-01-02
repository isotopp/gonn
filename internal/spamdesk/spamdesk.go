// Package spamdesk answers what the operator asks about spam: which hits the filter had,
// what is in an article and became of it, and what a rule would find. Each answer has the
// data for JSON, and those that a command prints have a text for the terminal. A Desk only
// looks, and holds no lock while it reads articles. A RuleBook has the operator's rules, and
// changes them.
package spamdesk

import (
	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/articles"
	"github.com/isotopp/gonn/internal/spamhits"
	"github.com/isotopp/gonn/internal/storage"
)

// Options are what New needs to build a Desk.
type Options struct {
	Articles  *articles.Store
	Storage   *storage.Manager
	Admission *admission.Service
	// Rules are only looked up.
	Rules *RuleBook
	// Hits is the list that admission fills.
	Hits *spamhits.List
	// PathIdentity returns the name of the site in Path.
	PathIdentity func() string
}

// Desk answers questions about spam. It can be used by several goroutines at once.
type Desk struct {
	articles     *articles.Store
	storage      *storage.Manager
	admission    *admission.Service
	rules        *RuleBook
	hits         *spamhits.List
	pathIdentity func() string
}

func New(options Options) *Desk {
	return &Desk{articles: options.Articles, storage: options.Storage, admission: options.Admission, rules: options.Rules, hits: options.Hits, pathIdentity: options.PathIdentity}
}
