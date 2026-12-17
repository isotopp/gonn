package docs_test

import (
	"io/fs"
	"os"
	"path"
	"slices"
	"testing"

	"gonn/docs"
)

// TestEveryFileIsEmbedded also finds names that go:embed leaves out of a
// directory by itself: those that begin with a dot or an underscore.
func TestEveryFileIsEmbedded(t *testing.T) {
	t.Parallel()
	var want []string
	for _, name := range files(t, os.DirFS(".")) {
		// The Finder makes .DS_Store files; they are no part of the docs.
		if path.Ext(name) != ".go" && path.Base(name) != ".DS_Store" {
			want = append(want, name)
		}
	}
	got := files(t, docs.Files)
	for _, name := range want {
		if !slices.Contains(got, name) {
			t.Errorf("docs/%s is not embedded: add it to the go:embed line of docs/embed.go, or rename it", name)
		}
	}
	for _, name := range got {
		if !slices.Contains(want, name) {
			t.Errorf("docs/%s is embedded, but does not belong to the documentation", name)
		}
	}
}

func files(t *testing.T, tree fs.FS) []string {
	t.Helper()
	var names []string
	err := fs.WalkDir(tree, ".", func(name string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			names = append(names, name)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return names
}
