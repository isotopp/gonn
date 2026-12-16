package metadata

import "gonn/internal/articles"

// The article tables of the Store use the shared types of package articles.
type (
	History         = articles.History
	Headers         = articles.Headers
	BodyMetadata    = articles.BodyMetadata
	Article         = articles.Article
	PostOwnership   = articles.PostOwnership
	Filing          = articles.Filing
	Arrival         = articles.Arrival
	GroupArticle    = articles.GroupArticle
	GroupWatermarks = articles.GroupWatermarks
	GroupSummary    = articles.GroupSummary
	GroupMembership = articles.GroupMembership
	IndexedArticle  = articles.IndexedArticle
	BufferReference = articles.BufferReference
	BufferArticle   = articles.BufferArticle
	MetabufTurn     = articles.MetabufTurn
)

// The errors of the article tables, under their names in package articles.
var (
	ErrKnown   = articles.ErrKnown
	ErrUnknown = articles.ErrUnknown
)
