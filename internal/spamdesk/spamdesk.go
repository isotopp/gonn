// Package spamdesk answers what the operator asks about spam: which hits the filter had,
// and what is in an article and became of it. Each answer has the data for JSON, and those
// that a command prints have a text for the terminal. A Desk only looks, and holds no lock
// while it does.
package spamdesk

import (
	"gonn/internal/admission"
	"gonn/internal/articles"
	"gonn/internal/spamhits"
)

// Options are what New needs to build a Desk.
type Options struct {
	Articles  *articles.Store
	Admission *admission.Service
	// Hits is the list that admission fills.
	Hits *spamhits.List
	// PathIdentity returns the name of the site in Path.
	PathIdentity func() string
}

// Desk answers questions about spam. It can be used by several goroutines at once.
type Desk struct {
	articles     *articles.Store
	admission    *admission.Service
	hits         *spamhits.List
	pathIdentity func() string
}

func New(options Options) *Desk {
	return &Desk{articles: options.Articles, admission: options.Admission, hits: options.Hits, pathIdentity: options.PathIdentity}
}
