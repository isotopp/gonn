// Package docs holds the documentation of gonn, which the daemon serves as
// web pages (internal/handbooks makes them). Each handbook is a tree of its
// own, and each file of this directory but the Go sources is in one of them.
package docs

import (
	"embed"
	"io/fs"
)

// Operator is the operators' handbook: everything that is for no other
// readers. A new entry beside these needs a place in the line below; a test
// finds a forgotten one.
//
//go:embed README.md examples handbook handouts reference
var Operator embed.FS

//go:embed peer
var peer embed.FS

// Peer is the handbook for the administrators of peers, in peer/.
var Peer = sub(peer, "peer")

//go:embed reader
var reader embed.FS

// Reader is the handbook for people with a reader account, in reader/.
var Reader = sub(reader, "reader")

func sub(files embed.FS, directory string) fs.FS {
	tree, err := fs.Sub(files, directory)
	if err != nil {
		panic(err)
	}
	return tree
}
