package docs_test

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"gonn/internal/handbooks"
)

// TestEachFileIsInOneHandbook also finds names that go:embed leaves out of a
// directory by itself: those that begin with a dot or an underscore.
func TestEachFileIsInOneHandbook(t *testing.T) {
	t.Parallel()
	for _, problem := range misplaced(t, os.DirFS("."), handbooks.Published) {
		t.Error(problem)
	}
}

func TestMisplacedFilesAreFound(t *testing.T) {
	t.Parallel()
	tree := func(names ...string) fstest.MapFS {
		made := fstest.MapFS{}
		for _, name := range names {
			made[name] = &fstest.MapFile{}
		}
		return made
	}
	docs := tree("embed.go", "README.md", "peer/README.md", "peer/_draft.md", "reader/README.md")
	got := misplaced(t, docs, []handbooks.Handbook{
		{Name: "operator", Source: "docs", Files: tree("README.md", "peer/README.md", "old.md")},
		{Name: "peer", Source: "docs/peer", Files: tree("README.md")},
		{Name: "elsewhere", Source: "manual", Files: tree("README.md")},
	})
	want := []string{
		"docs/old.md is in the handbook operator, but not a file of the documentation",
		"docs/peer/README.md is in two handbooks, operator and peer",
		"docs/peer/_draft.md is in no handbook: add it to a go:embed line of docs/embed.go, or rename it",
		"docs/reader/README.md is in no handbook: add it to a go:embed line of docs/embed.go, or rename it",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// misplaced compares docs/ with the handbooks made from it, and says which
// files are not in exactly one.
func misplaced(t *testing.T, docs fs.FS, books []handbooks.Handbook) []string {
	t.Helper()
	holder := map[string]string{}
	var problems []string
	for _, book := range books {
		for _, name := range files(t, book.Files) {
			name = path.Join(book.Source, name)
			if other, found := holder[name]; found {
				problems = append(problems, fmt.Sprintf("%s is in two handbooks, %s and %s", name, other, book.Name))
			}
			holder[name] = book.Name
		}
	}
	for _, name := range files(t, docs) {
		// The Finder makes .DS_Store files; they are no part of the docs.
		if path.Ext(name) == ".go" || path.Base(name) == ".DS_Store" {
			continue
		}
		name = path.Join("docs", name)
		if _, found := holder[name]; !found {
			problems = append(problems, name+" is in no handbook: add it to a go:embed line of docs/embed.go, or rename it")
		}
		delete(holder, name)
	}
	for name, book := range holder {
		// A handbook need not come from docs/.
		if strings.HasPrefix(name, "docs/") {
			problems = append(problems, fmt.Sprintf("%s is in the handbook %s, but not a file of the documentation", name, book))
		}
	}
	slices.Sort(problems)
	return problems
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
