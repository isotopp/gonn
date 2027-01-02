package handbooks_test

import (
	"html"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/handbooks"
)

var (
	address = regexp.MustCompile(`<[^>]*\s(?:href|src)="([^"]*)"`)
	// A heading of a file that is no page here, for GitHub's address.
	markdownHeading = regexp.MustCompile(`(?m)^#+ (.*)$`)
)

const github = "https://github.com/isotopp/gonn"

// TestPublished follows every link from the start page of each handbook that
// gonn serves, as a browser would.
func TestPublished(t *testing.T) {
	t.Parallel()
	files := render(t, handbooks.Published...)
	seen := map[string]bool{}
	var visit func(path string)
	visit = func(path string) {
		if seen[path] {
			return
		}
		seen[path] = true
		if strings.HasPrefix(files[path].ContentType, "text/plain") {
			return
		}
		page := string(files[path].Body) // or a picture, which obeys the same policy
		noInlineCode(t, path, page)
		if n := strings.Count(page, "<h1"); n != 1 && strings.HasPrefix(files[path].ContentType, "text/html") {
			t.Errorf("%s has %d headings of level 1, want one", path, n)
		}
		for _, match := range address.FindAllStringSubmatch(page, -1) {
			link, err := url.Parse(html.UnescapeString(match[1]))
			if err != nil {
				t.Errorf("%s: %v", path, err)
				continue
			}
			if link.Host != "" {
				if strings.HasPrefix(match[1], github+"/") {
					inRepository(t, path, link)
				}
				continue
			}
			target := link.Path
			switch target {
			case "/", stylesheet:
				continue // not made here
			case "":
				target = path
			}
			file, found := files[target]
			if !found {
				t.Errorf("%s: link to %s, which does not exist", path, link)
				continue
			}
			if link.Fragment != "" && !strings.Contains(string(file.Body), ` id="`+link.Fragment+`"`) {
				t.Errorf("%s: link to %s, a heading that does not exist", path, link)
			}
			visit(target)
		}
	}
	visit("/handbooks/")
	for _, book := range handbooks.Published {
		if book.Title == "" || book.Readers == "" {
			t.Errorf("handbook %s has no title, or does not say whom it is for", book.Name)
		}
		visit("/handbooks/" + book.Name + "/")
	}
	for path := range files {
		if !seen[path] {
			t.Errorf("no link leads to %s", path)
		}
	}
}

// inRepository checks a link to the public source against the working tree.
func inRepository(t *testing.T, page string, link *url.URL) {
	t.Helper()
	parts := strings.SplitN(strings.TrimPrefix(link.Path, "/isotopp/gonn/"), "/", 3)
	if len(parts) != 3 || parts[1] != "main" {
		t.Errorf("%s: link to %s, not to a file of the branch main", page, link)
		return
	}
	file := filepath.Join("../..", parts[2])
	info, err := os.Stat(file)
	if err != nil || info.IsDir() != (parts[0] == "tree") {
		t.Errorf("%s: link to %s: not there, or a directory without its last slash", page, link)
		return
	}
	if link.Fragment == "" {
		return
	}
	content, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, heading := range markdownHeading.FindAllStringSubmatch(string(content), -1) {
		if strings.ReplaceAll(strings.ToLower(heading[1]), " ", "-") == link.Fragment {
			return
		}
	}
	t.Errorf("%s: link to %s, a heading that does not exist", page, link)
}

// BenchmarkPublished is the time that the pages add to a start of gonn.
func BenchmarkPublished(b *testing.B) {
	for b.Loop() {
		if _, err := handbooks.Render(handbooks.Published, stylesheet); err != nil {
			b.Fatal(err)
		}
	}
}
