package handbooks_test

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/isotopp/gonn/internal/handbooks"
)

const stylesheet = "/handbooks/style.css"

// tree makes the files of a made-up handbook from pairs of name and content.
func tree(files ...string) fstest.MapFS {
	made := fstest.MapFS{}
	for i := 0; i < len(files); i += 2 {
		made[files[i]] = &fstest.MapFile{Data: []byte(files[i+1])}
	}
	return made
}

// cooking is a made-up handbook whose source is in manuals/cooking.
func cooking(files ...string) handbooks.Handbook {
	return handbooks.Handbook{Name: "cooking", Title: "Cookery book", Files: tree(files...), Source: "manuals/cooking"}
}

func render(t *testing.T, books ...handbooks.Handbook) map[string]handbooks.File {
	t.Helper()
	files, err := handbooks.Render(books, stylesheet)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// onePage renders text below a title, as the only page of a handbook.
func onePage(t *testing.T, text string) string {
	t.Helper()
	files := render(t, cooking("README.md", "# Start\n\n"+text))
	return string(files["/handbooks/cooking/"].Body)
}

func contains(t *testing.T, page string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(page, part) {
			t.Errorf("the page lacks %s\n%s", part, page)
		}
	}
}

func TestPathsAndContentTypes(t *testing.T) {
	t.Parallel()
	files := render(t, cooking(
		"README.md", "# Start",
		"soups/README.md", "# Soups",
		"soups/01-leek.md", "# Leek soup",
		"tools/oven.conf", "heat <high>\n",
		"tools/oven.svg", "<svg/>",
	))
	const page, plain = "text/html; charset=utf-8", "text/plain; charset=utf-8"
	want := map[string]string{
		"/handbooks/":                        page,
		"/handbooks/cooking/":                page,
		"/handbooks/cooking/soups/":          page,
		"/handbooks/cooking/soups/01-leek":   page,
		"/handbooks/cooking/tools/":          page,
		"/handbooks/cooking/tools/oven.conf": plain,
		"/handbooks/cooking/tools/oven.svg":  "image/svg+xml",
	}
	got := map[string]string{}
	for path, file := range files {
		got[path] = file.ContentType
	}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if body := string(files["/handbooks/cooking/tools/oven.conf"].Body); body != "heat <high>\n" {
		t.Errorf("the plain file became %q", body)
	}
	contains(t, string(files["/handbooks/cooking/soups/01-leek"].Body),
		"<!DOCTYPE html>", "<title>Leek soup – Cookery book</title>",
		`<link rel="stylesheet" href="/handbooks/style.css">`, `<h1 id="leek-soup">Leek soup</h1>`)
	contains(t, string(files["/handbooks/cooking/tools/"].Body),
		`<h1>Tools</h1>`, `<a href="/handbooks/cooking/tools/oven.conf">oven.conf</a>`)
}

func TestListOfHandbooks(t *testing.T) {
	t.Parallel()
	garden := handbooks.Handbook{Name: "garden", Title: "Garden & yard", Readers: "For people with <green> fingers.", Files: tree("README.md", "# Garden")}
	kitchen := cooking("README.md", "# Start")
	kitchen.Readers = "For people who cook."
	list := string(render(t, kitchen, garden)["/handbooks/"].Body)
	contains(t, list, "<title>Handbooks – gonn</title>", "<h1>Handbooks</h1>", `<link rel="stylesheet" href="/handbooks/style.css">`,
		"For people who cook.", "For people with &lt;green&gt; fingers.")
	_, text, _ := strings.Cut(list, "<main")
	if got, want := links(text), []string{"/handbooks/cooking/ Cookery book", "/handbooks/garden/ Garden &amp; yard"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// The addresses are those that GitHub gives these headings.
func TestHeadingAddresses(t *testing.T) {
	t.Parallel()
	page := onePage(t, strings.Join([]string{
		"## Let's Encrypt with certbot",
		"## Apache mod_md",
		"## `GET /groups/{group}/articles/{number}`",
		"## Größe & Zweck",
		"## Then — *now* and [later](#start)",
		"## \\<site name>",
		"## Twice",
		"## Twice",
		"## Twice 1",
		"## Twice",
		"Setext\n---",
	}, "\n\n"))
	text, _, _ := strings.Cut(page, "</main>") // the headings of the navigation come later
	var got []string
	for _, match := range regexp.MustCompile(`<h\d id="([^"]*)"`).FindAllStringSubmatch(text, -1) {
		got = append(got, match[1])
	}
	want := []string{
		"start", "lets-encrypt-with-certbot", "apache-mod_md", "get-groupsgrouparticlesnumber",
		"größe--zweck", "then--now-and-later", "site-name",
		"twice", "twice-1", "twice-1-1", "twice-2", "setext",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestLinks(t *testing.T) {
	t.Parallel()
	garden := handbooks.Handbook{Name: "garden", Title: "Garden book", Source: "manuals/garden", Files: tree(
		"README.md", "# Garden\n\n## Leeks\n\nSee [soup](../cooking/soups/01-leek.md#you-need).")}
	files := render(t, garden, cooking(
		"README.md", "# Start",
		"soups/README.md", "# Soups",
		"tools/oven.conf", "",
		"tools/oven.svg", "<svg/>",
		"soups/02-pea.md", "# Pea soup",
		"soups/01-leek.md", `# Leek soup

## You need

[here](#you-need) [page](02-pea.md) [heading](02-pea.md#pea-soup) [start](../README.md)
[readme](README.md) [directory](./) [list](../tools/) [file](../tools/oven.conf)
[other book](../../garden/README.md#leeks) [by reference][ref]
[outside](../../../README.md#quick-start) [outside directory](../../../developer/)
[web](https://example.org/a?b=c&d=e#f) [mail](mailto:cook@example.org) <https://example.net/>

![The oven](../tools/oven.svg)

[ref]: 02-pea.md
`))
	contains(t, string(files["/handbooks/cooking/soups/01-leek"].Body),
		`<a href="#you-need">here</a>`,
		`<a href="/handbooks/cooking/soups/02-pea">page</a>`,
		`<a href="/handbooks/cooking/soups/02-pea#pea-soup">heading</a>`,
		`<a href="/handbooks/cooking/">start</a>`,
		`<a href="/handbooks/cooking/soups/">readme</a>`,
		`<a href="/handbooks/cooking/soups/">directory</a>`,
		`<a href="/handbooks/cooking/tools/">list</a>`,
		`<a href="/handbooks/cooking/tools/oven.conf">file</a>`,
		`<a href="/handbooks/garden/#leeks">other book</a>`,
		`<a href="/handbooks/cooking/soups/02-pea">by reference</a>`,
		`<a href="https://github.com/isotopp/gonn/blob/main/README.md#quick-start">outside</a>`,
		`<a href="https://github.com/isotopp/gonn/tree/main/developer">outside directory</a>`,
		`<a href="https://example.org/a?b=c&amp;d=e#f">web</a>`,
		`<a href="mailto:cook@example.org">mail</a>`,
		`<a href="https://example.net/">https://example.net/</a>`,
		`<img src="/handbooks/cooking/tools/oven.svg" alt="The oven">`)
	contains(t, string(files["/handbooks/garden/"].Body),
		`<a href="/handbooks/cooking/soups/01-leek#you-need">soup</a>`)
}

func TestErrorsNameFileAndLine(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct{ text, want string }{
		"raw HTML in a line":   {"one\ntwo <name> three", "manuals/cooking/README.md:4: HTML "},
		"raw HTML as a block":  {"one\n\n<div>\ntwo\n</div>", "manuals/cooking/README.md:5: HTML "},
		"a comment":            {"<!-- later -->", "manuals/cooking/README.md:3: HTML "},
		"raw HTML in a table":  {"| a |\n|---|\n| <b> |", "manuals/cooking/README.md:5: HTML "},
		"a missing page":       {"one\n\n- [soup](other.md)", "manuals/cooking/README.md:5: link other.md: "},
		"a missing heading":    {"[x](#nowhere)", "manuals/cooking/README.md:3: link #nowhere: "},
		"a heading of a file":  {"[x](a.conf#top)", "manuals/cooking/README.md:3: link a.conf#top: "},
		"above the repository": {"[x](../../../x)", "manuals/cooking/README.md:3: link ../../../x: "},
		"a path from the root": {"[x](/handbooks/)", "manuals/cooking/README.md:3: link /handbooks/: "},
		"another scheme":       {"[x](javascript:alert)", "manuals/cooking/README.md:3: link javascript:alert: "},
		"a placeholder":        {"<host:port>", "manuals/cooking/README.md:3: link host:port: "},
		"a picture elsewhere":  {"![x](https://example.org/x.svg)", "manuals/cooking/README.md:3: picture https://example.org/x.svg: "},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := handbooks.Render([]handbooks.Handbook{
				cooking("README.md", "# Start\n\n"+test.text, "a.conf", "")}, stylesheet)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got %v, want %q", err, test.want)
			}
		})
	}

	_, err := handbooks.Render([]handbooks.Handbook{
		cooking("README.md", "# Start\n\n<b>\n\n[x](#no)", "a.md", "no title")}, stylesheet)
	for _, want := range []string{"README.md:3: ", "README.md:5: ", "a.md:1: "} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want all errors at once, also %q", err, want)
		}
	}
	_, err = handbooks.Render([]handbooks.Handbook{cooking("README.md", "# Start", "a.md", "# A", "a", "")}, stylesheet)
	if err == nil || !strings.Contains(err.Error(), "/handbooks/cooking/a") {
		t.Errorf("got %v for two files with one address", err)
	}
}

func TestNavigation(t *testing.T) {
	t.Parallel()
	files := render(t, cooking(
		"README.md", "# Start",
		"baking/pan.txt", "",
		"soups/01-leek.md", "# Leek soup",
		"soups/02-pea.md", "# Pea soup\n\n## You need\n\n### Water & peas\n\n#### Detail\n\n## Steps",
		"soups/README.md", "# All soups",
		"tarts/x/plum.md", "# Plum tart",
	))
	page := string(files["/handbooks/cooking/soups/02-pea"].Body)

	contains(t, page, `<a class="skip" href="#Text">`, `<main id="Text"`, `<a href="/handbooks/">`,
		`<a href="/">gonn</a>`, `<a href="#Chapters">`, `<a href="#Contents">`)
	if got, want := links(nav(t, page, "Chapters")), []string{
		"/handbooks/cooking/ Start",
		"/handbooks/cooking/soups/ All soups",
		"/handbooks/cooking/soups/01-leek Leek soup",
		"/handbooks/cooking/soups/02-pea Pea soup (page)",
		"/handbooks/cooking/tarts/ Tarts",
		"/handbooks/cooking/baking/ Baking",
	}; !slices.Equal(got, want) {
		t.Errorf("chapters:\ngot  %q\nwant %q", got, want)
	}
	if got, want := links(nav(t, page, "On this page")), []string{
		"#you-need You need", "#water--peas Water &amp; peas", "#steps Steps",
	}; !slices.Equal(got, want) {
		t.Errorf("contents: got %q, want %q", got, want)
	}

	// On a phone, and without a stylesheet, the text comes before the long
	// list of chapters.
	if strings.Index(page, "<main") > strings.Index(page, `<nav class="chapters"`) {
		t.Error("the chapters come before the text")
	}

	for path, want := range map[string][]string{
		"soups/":        {"/handbooks/cooking/soups/01-leek Leek soup"},
		"soups/01-leek": {"/handbooks/cooking/soups/ All soups", "/handbooks/cooking/soups/02-pea Pea soup"},
		"soups/02-pea":  {"/handbooks/cooking/soups/01-leek Leek soup"},
		"tarts/x/plum":  {"/handbooks/cooking/tarts/ Tarts"},
		"":              nil,
		"baking/":       nil,
	} {
		page := string(files["/handbooks/cooking/"+path].Body)
		if want == nil {
			if strings.Contains(page, `aria-label="Previous and next"`) {
				t.Errorf("%q has a previous or next page", path)
			}
			continue
		}
		if got := links(nav(t, page, "Previous and next")); !slices.Equal(got, want) {
			t.Errorf("%q: got %q, want %q", path, got, want)
		}
	}
	// A list of files is not a chapter: its part is marked instead.
	contains(t, string(files["/handbooks/cooking/tarts/x/"].Body), `<a href="/handbooks/cooking/tarts/" aria-current="true">`)
}

// nav returns the navigation area with a label, or with a heading that names
// it.
func nav(t *testing.T, page, label string) string {
	t.Helper()
	_, rest, found := strings.Cut(page, `aria-label="`+label+`"`)
	if heading := regexp.MustCompile(`<nav [^>]*aria-labelledby="(\w+)">\s*<h2 id="(\w+)">` + label + `</h2>`).FindStringSubmatchIndex(page); heading != nil {
		if page[heading[2]:heading[3]] != page[heading[4]:heading[5]] {
			t.Errorf("the area %q has the name of another heading", label)
		}
		rest, found = page[heading[1]:], true
	}
	if !found {
		t.Fatalf("no navigation area %q in\n%s", label, page)
	}
	area, _, _ := strings.Cut(rest, "</nav>")
	return area
}

var anchor = regexp.MustCompile(`<a [^>]*href="([^"]*)"(?: aria-current="([^"]*)")?[^>]*>(?:<span>[^<]*</span> )?([^<]*)</a>`)

// links returns "address text" for each link of a piece of a page, with the
// value of aria-current behind it.
func links(area string) []string {
	var found []string
	for _, match := range anchor.FindAllStringSubmatch(area, -1) {
		link := match[1] + " " + match[3]
		if match[2] != "" {
			link += " (" + match[2] + ")"
		}
		found = append(found, link)
	}
	return found
}

func TestTablesListsAndCode(t *testing.T) {
	t.Parallel()
	page := onePage(t, "## Sizes & \"shapes\"\n\n| a | b |\n|:--|--:|\n| 1 | 2 |\n\n- [ ] open\n- [x] done\n\n"+
		"```sh\ncat <in\n```\n\n    plain\n")
	contains(t, page,
		`<div class="table" role="group" aria-label="Table: Sizes &amp; &#34;shapes&#34;" tabindex="0"><table>`,
		`<td align="left">1</td>`, `<td align="right">2</td>`, "</table>\n</div>",
		`<input type="checkbox" disabled aria-label="To do"> open`,
		`<input type="checkbox" disabled checked aria-label="Done"> done`,
		`<pre role="group" aria-label="Code: Sizes &amp; &#34;shapes&#34;" tabindex="0"><code class="language-sh">cat &lt;in`,
		`tabindex="0"><code>plain`)
	noInlineCode(t, "the page", page)
}

// The charts of the web interfaces link to the rows of metrics.
func TestRowsOfMetricsHaveAddresses(t *testing.T) {
	t.Parallel()
	page := onePage(t, "| Series | b |\n|---|---|\n| `gonn_a_total` | 1 |\n| `gonn_b`, `gonn_c` | 2 |\n| `gonn_a_total` | 3 |\n| `other` | `gonn_d` |\n| gonn_e | |\n| | |\n")
	contains(t, page, `<tr id="gonn_a_total">`, `<tr id="gonn_b">`)
	if n := strings.Count(page, "<tr id="); n != 2 {
		t.Errorf("%d rows have an address, want 2\n%s", n, page)
	}
}

// recipe is a page with a diagram. The digest is the output of
// printf 'flowchart TB\naccDescr: Leeks go into a pot.\n L --> P\n' | shasum -a 256
const (
	recipe = "# Leek soup\n\n## The pot\n\n```mermaid\nflowchart TB\naccDescr: Leeks go into a pot.\n L --> P\n```\n"
	digest = "sha256:c5d1b44818032fdeb21854838c0fabb1be82cf971f5549e1f58ad065e94e29ec"
	drawn  = "soups/01-leek-the-pot.svg"
)

func TestDiagramIsAPicture(t *testing.T) {
	t.Parallel()
	files := render(t, cooking("soups/01-leek.md", recipe, drawn, "<svg><!-- "+digest+" --></svg>"))
	page := string(files["/handbooks/cooking/soups/01-leek"].Body)
	contains(t, page, `<p class="diagram"><img src="/handbooks/cooking/soups/01-leek-the-pot.svg" alt="Leeks go into a pot."></p>`)
	if strings.Contains(page, "flowchart") {
		t.Errorf("the page still shows the source of the diagram\n%s", page)
	}
}

func TestDiagramErrors(t *testing.T) {
	t.Parallel()
	picture := "<svg><!-- " + digest + " --></svg>"
	for name, test := range map[string]struct {
		files []string
		want  []string
	}{
		"no picture": {[]string{"soups/01-leek.md", recipe},
			[]string{"01-leek.md:5:", "draw manuals/cooking/" + drawn, digest}},
		"changed source": {[]string{"soups/01-leek.md", strings.Replace(recipe, "L --> P", "L --> Q", 1), drawn, picture},
			[]string{"01-leek.md:5:", "draw manuals/cooking/" + drawn, "sha256:"}},
		"two below one heading": {[]string{"soups/01-leek.md", recipe + recipe[strings.Index(recipe, "```"):], drawn, picture},
			[]string{"01-leek.md:10:", "a second diagram"}},
		"no text alternative": {[]string{"soups/01-leek.md", strings.Replace(recipe, "accDescr", "%% ", 1), drawn, picture},
			[]string{"01-leek.md:5:", "accDescr"}},
	} {
		_, err := handbooks.Render([]handbooks.Handbook{cooking(test.files...)}, stylesheet)
		if err == nil {
			t.Errorf("%s: no error", name)
			continue
		}
		for _, want := range test.want {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: the error lacks %q: %v", name, want, err)
			}
		}
	}
}

var inline = regexp.MustCompile(`(?i)<(script|style)|<[^>]*\s(style|on\w+)=`)

func noInlineCode(t *testing.T, name, page string) {
	t.Helper()
	if found := inline.FindString(page); found != "" {
		t.Errorf("%s has %s, which the content security policy forbids", name, found)
	}
}
