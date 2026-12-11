// Package web holds the built peer subscription app for the daemon to serve.
// Run npm run build here, or make web, to refresh dist/.
package web

import "embed"

// Dist holds the built app: dist/index.html and dist/assets/.
//
//go:embed dist/index.html dist/assets/*
var Dist embed.FS
