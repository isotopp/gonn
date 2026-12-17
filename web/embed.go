// Package web holds the pages the daemon serves over HTTPS.
//
//   - peers/ is the peers' subscription app, served at /peers/.
//   - readers/ is the newsreader, served at /readers/.
//   - start/ is the page at /, which links to the two. It is a Go template
//     and a stylesheet, and needs no build.
//
// Each app has its own index.html and src/, and is built on its own into
// dist/peers/ and dist/readers/. Run npm run build here, or make web, to
// refresh dist/.
package web

import (
	"embed"
	"io/fs"
)

// Vite can give an asset a name that begins with an underscore, which only
// the all: form embeds.
//
//go:embed all:dist/peers all:dist/readers start
var files embed.FS

// Peers and Readers are the built apps: index.html and assets/. Start is
// the start page: index.html, a template that takes the site.WebSettings,
// and start.css.
var (
	Peers   = sub("dist/peers")
	Readers = sub("dist/readers")
	Start   = sub("start")
)

func sub(dir string) fs.FS {
	tree, err := fs.Sub(files, dir)
	if err != nil {
		panic(err)
	}
	return tree
}
