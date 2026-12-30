package docs_test

import (
	"io/fs"
	"os"
	"regexp"
	"testing"
)

// TestTheExamplesNameTheImageOfTheNewestRelease compares each number of the
// container image in the documentation with CHANGELOG.md. Its first heading with
// a version is the newest release; changes without a release stand above it.
func TestTheExamplesNameTheImageOfTheNewestRelease(t *testing.T) {
	t.Parallel()
	changes, err := os.ReadFile("../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	release := regexp.MustCompile(`(?m)^## v([0-9]+\.[0-9]+\.[0-9]+) `).FindSubmatch(changes)
	if release == nil {
		t.Fatal("CHANGELOG.md has no release")
	}
	newest := string(release[1])
	image := regexp.MustCompile(`ghcr\.io/isotopp/gonn:([0-9][0-9.]*)`)
	in := map[string]bool{}
	docs := os.DirFS(".")
	for _, name := range files(t, docs) {
		text, err := fs.ReadFile(docs, name)
		if err != nil {
			t.Fatal(err)
		}
		for _, found := range image.FindAllSubmatch(text, -1) {
			in[name] = true
			if version := string(found[1]); version != newest {
				t.Errorf("docs/%s names the image %s, but the newest release is %s: chapter 16 of the handbook has the command that sets it", name, version, newest)
			}
		}
	}
	for _, name := range []string{"examples/quadlet/gonn.container", "handbook/18-containers.md"} {
		if !in[name] {
			t.Errorf("docs/%s names no version of the image", name)
		}
	}
}
