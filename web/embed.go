// Package web holds the pages the daemon serves over HTTPS.
//
//   - peers/ is the peers' subscription app, served below /peers/.
//   - readers/ is the newsreader, served below /readers/.
//   - admin/ is the admin app, served below /admin/.
//   - shared/ has what the newsreader and the admin app both need: colours,
//     controls, the login, dialogs, and the way to a JSON interface.
//   - start/ is the page at /, which leads to the apps and to the handbooks. It
//     is a Go template and needs no build. Its stylesheet, style.css, is also
//     that of the handbooks.
//
// The addresses of the pages in the admin app are in web/admin/src/pages.ts. Each
// app has its own index.html and src/, and is built on its own into
// the directory of its version, such as dist/peers/v1/ for /peers/v1/. Run
// npm run build here, or make web, to refresh dist/.
//
// A new version of an app needs the operator's approval (ADR 0001 of the
// epic web-versions-and-handbooks). To add v2 of the peers' app beside v1:
//
//   - Give v2 a source directory of its own, such as peers-v2/, and leave
//     peers/ to v1.
//   - Add a script to package.json that builds it with --base /peers/v2/
//     into dist/peers/v2, and call it from the build script.
//   - Add v2 to the Versions of Peers below.
//   - Set Current to v2 when /peers/ should lead there.
//
// The server needs no other change.
package web

import (
	"embed"
	"io/fs"
	"regexp"
)

// Vite can give an asset a name that begins with an underscore, which only
// the all: form embeds.
//
//go:embed all:dist/admin all:dist/peers all:dist/readers start
var files embed.FS

// App is a web app with the versions that are served side by side.
type App struct {
	// Current names the version that the path without a version leads to.
	Current  string
	Versions []Version
}

// Version is one build of an app: index.html and assets/. Name is its part
// of the path, such as v1.
type Version struct {
	Name  string
	Files fs.FS
}

var pageScript = regexp.MustCompile(`<script[^>]* src="[^"]*/([^"/]+)\.js"`)

// Build names a build: the name of its page's script, without its path and .js. Vite
// makes that name from the content, and the page can read it from its own script
// element. It is empty if the page has no script.
func (v Version) Build() string {
	page, err := fs.ReadFile(v.Files, "index.html")
	if err != nil {
		return ""
	}
	if match := pageScript.FindSubmatch(page); match != nil {
		return string(match[1])
	}
	return ""
}

// Peers, Readers and Admin are the built apps. Start is the start page: index.html,
// a template that internal/management fills, and style.css.
var (
	Peers = App{Current: "v1", Versions: []Version{
		{Name: "v1", Files: sub("dist/peers/v1")},
	}}
	Readers = App{Current: "v1", Versions: []Version{
		{Name: "v1", Files: sub("dist/readers/v1")},
	}}
	Admin = App{Current: "v1", Versions: []Version{
		{Name: "v1", Files: sub("dist/admin/v1")},
	}}
	Start = sub("start")
)

func sub(dir string) fs.FS {
	tree, err := fs.Sub(files, dir)
	if err != nil {
		panic(err)
	}
	return tree
}
