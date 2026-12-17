// Package docs holds the documentation of gonn, which the daemon serves as
// web pages (internal/handbooks makes them).
package docs

import "embed"

// Files is every file of this directory but the Go sources. A new entry
// beside these needs a place in the line below; a test finds a forgotten one.
//
//go:embed README.md examples handbook handouts reference
var Files embed.FS
