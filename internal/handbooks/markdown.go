package handbooks

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"html"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// repository is where links go that leave the handbooks.
const repository = "https://github.com/isotopp/gonn"

// converter knows the Markdown of GitHub. By default goldmark aligns tables
// with style attributes, which the content security policy forbids.
var converter = goldmark.New(
	goldmark.WithExtensions(
		extension.NewTable(extension.WithTableCellAlignMethod(extension.TableCellAlignAttribute)),
		extension.Strikethrough, extension.Linkify, extension.TaskList),
	// A smaller number goes before the renderers of goldmark.
	goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(blocks{}, 1))),
)

// markdown is the parsed text of a page.
type markdown struct {
	// source is the path of the file in the repository.
	source  string
	content []byte
	tree    ast.Node
	// headings are those for the contents of the page, ids all addresses.
	headings []heading
	ids      map[string]bool
}

type heading struct {
	Level    int
	ID, Text string
}

func (l *library) problem(m *markdown, node ast.Node, format string, args ...any) {
	line := 1 + bytes.Count(m.content[:max(0, node.Pos())], []byte("\n"))
	l.problems = append(l.problems, fmt.Errorf("%s:%d: %s", m.source, line, fmt.Sprintf(format, args...)))
}

// parse reads the text of a page, with its title and the addresses of its
// headings. Links have to wait until all pages are parsed.
func (l *library) parse(p *page, source string, content []byte) {
	m := &markdown{source: source, content: content, ids: map[string]bool{}}
	m.tree = converter.Parser().Parse(text.NewReader(content))
	p.markdown = m
	section, id := "", ""
	drawn := "" // the last heading with a diagram
	_ = ast.Walk(m.tree, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := node.(type) {
		case *ast.HTMLBlock, *ast.RawHTML:
			l.problem(m, node, `HTML is not shown: put it in backquotes, or write \< for the character`)
		case *ast.Heading:
			section = m.plainText(node)
			id = m.address(section)
			node.SetAttributeString("id", []byte(id))
			if node.Level == 1 && p.Title == "" {
				p.Title = section
			}
			if node.Level == 2 || node.Level == 3 {
				m.headings = append(m.headings, heading{node.Level, id, section})
			}
		case *ast.FencedCodeBlock, *ast.CodeBlock:
			node.SetAttributeString(labelAttribute, "Code: "+section)
			if m.isDiagram(node) {
				if id == drawn {
					l.problem(m, node, "a second diagram below the same heading: give it a heading of its own, which names its picture")
				}
				drawn = id
				node.SetAttributeString(pictureAttribute, strings.TrimSuffix(source, ".md")+"-"+id+".svg")
			}
		case *extast.Table:
			node.SetAttributeString(labelAttribute, "Table: "+section)
		case *extast.TableRow:
			if name := m.metricOf(node); name != "" && !m.ids[name] {
				m.ids[name] = true
				node.SetAttributeString("id", []byte(name))
			}
		}
		return ast.WalkContinue, nil
	})
	if p.Title == "" {
		l.problem(m, m.tree, "the page has no title: begin it with a heading of level 1")
	}
}

var metricName = regexp.MustCompile(`^gonn_[a-z0-9_]+$`)

// metricOf returns the name of the metric that a row of a table begins with, or "". The
// first row for a metric has its name as address, so that the charts of the web
// interfaces can link to it.
func (m *markdown) metricOf(row ast.Node) string {
	if cell := row.FirstChild(); cell != nil {
		if code, ok := cell.FirstChild().(*ast.CodeSpan); ok {
			if name := m.plainText(code); metricName.MatchString(name) {
				return name
			}
		}
	}
	return ""
}

var tag = regexp.MustCompile(`<[^>]*>`)

// plainText is what a reader sees of a heading, without code or emphasis.
func (m *markdown) plainText(node ast.Node) string {
	var out bytes.Buffer
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		_ = converter.Renderer().Render(&out, m.content, child) // a buffer takes everything
	}
	return html.UnescapeString(tag.ReplaceAllString(out.String(), ""))
}

// address returns the address that GitHub gives a heading: its letters,
// digits, underscores and hyphens in lower case, with hyphens for spaces, and
// a number if the page has it already.
func (m *markdown) address(title string) string {
	id := strings.Map(func(r rune) rune {
		switch {
		case r == ' ':
			return '-'
		case r == '-', unicode.In(r, unicode.L, unicode.M, unicode.N, unicode.Pc):
			return unicode.ToLower(r)
		}
		return -1
	}, title)
	unique := id
	for n := 1; m.ids[unique]; n++ {
		unique = fmt.Sprintf("%s-%d", id, n)
	}
	m.ids[unique] = true
	return unique
}

// render returns the text of a page as HTML, with links that work on the web.
func (l *library) render(p *page) string {
	m := p.markdown
	_ = ast.Walk(m.tree, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := node.(type) {
		case *ast.Link:
			target, err := l.resolve(p, string(node.Destination))
			if err != nil {
				l.problem(m, node, "link %s: %v", node.Destination, err)
			}
			node.Destination = []byte(target)
		case *ast.AutoLink:
			address := string(node.URL(m.content))
			if node.AutoLinkType == ast.AutoLinkURL && !external(address) {
				l.problem(m, node, "link %s: not a web address; put a placeholder in backquotes", address)
			}
		case *ast.Image:
			target, err := l.resolve(p, string(node.Destination))
			if err == nil && !strings.HasPrefix(target, root) {
				err = errors.New("a picture must be a file of a handbook")
			}
			if err != nil {
				l.problem(m, node, "picture %s: %v", node.Destination, err)
			}
			node.Destination = []byte(target)
		case *ast.FencedCodeBlock:
			if m.isDiagram(node) {
				l.diagram(m, node)
			}
		}
		return ast.WalkContinue, nil
	})
	var out bytes.Buffer
	_ = converter.Renderer().Render(&out, m.content, m.tree) // a buffer takes everything
	return out.String()
}

func (m *markdown) isDiagram(node ast.Node) bool {
	fenced, ok := node.(*ast.FencedCodeBlock)
	return ok && string(fenced.Language(m.content)) == "mermaid"
}

// description is the text alternative that Mermaid has in its source. GitHub
// uses it too.
var description = regexp.MustCompile(`(?m)^\s*accDescr:\s*(\S.*)$`)

// diagram finds the picture that is shown for a Mermaid block, since Mermaid
// itself needs JavaScript. It is drawn by hand and lies beside the page, with
// the name of the page and the address of the heading above the block, such as
// 01-concepts-the-services.svg. The digest in it tells which source it shows.
func (l *library) diagram(m *markdown, node ast.Node) {
	content := node.Lines().Value(m.content)
	if alt := description.FindSubmatch(content); alt != nil {
		node.SetAttributeString(labelAttribute, string(alt[1]))
	} else {
		l.problem(m, node, "the diagram has no text alternative: add a line accDescr: with a sentence on what it shows")
	}
	value, _ := node.AttributeString(pictureAttribute)
	picture := value.(string)
	address := l.files[picture]
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(content))
	if !bytes.Contains(l.out[address].Body, []byte(digest)) {
		l.problem(m, node, "the diagram has no picture, or has changed since: draw %s to match, then put <!-- %s --> into it",
			picture, digest)
	}
	node.SetAttributeString(pictureAttribute, address)
}

func external(address string) bool {
	parsed, err := url.Parse(address)
	return err == nil && slices.Contains([]string{"http", "https", "mailto"}, parsed.Scheme)
}

// resolve returns where a link on page p leads on the web.
func (l *library) resolve(p *page, destination string) (string, error) {
	if external(destination) {
		return destination, nil
	}
	link, err := url.Parse(destination)
	switch {
	case err != nil:
		return "", errors.New("not an address")
	case link.Scheme != "" || link.Host != "":
		return "", errors.New("only http, https and mailto lead out of the repository")
	case path.IsAbs(link.Path):
		return "", errors.New("write it relative to this file")
	}
	fragment := (&url.URL{Fragment: link.Fragment}).String()
	source := path.Join(path.Dir(p.markdown.source), link.Path)
	target := l.pages[source]
	if link.Path == "" {
		target = p
	}
	if target != nil {
		if link.Fragment != "" && (target.markdown == nil || !target.markdown.ids[link.Fragment]) {
			return "", errors.New("the page has no such heading")
		}
		if link.Path == "" {
			return fragment, nil
		}
		return (&url.URL{Path: target.URL}).String() + fragment, nil
	}
	if file, found := l.files[source]; found {
		if fragment != "" {
			return "", errors.New("a file that is no page has no headings")
		}
		return (&url.URL{Path: file}).String(), nil
	}
	if source == ".." || strings.HasPrefix(source, "../") {
		return "", errors.New("outside the repository")
	}
	for _, shelf := range l.shelves {
		if shelf.Source == "." || strings.HasPrefix(source+"/", shelf.Source+"/") {
			return "", errors.New("no such file")
		}
	}
	if source == "." {
		return repository + fragment, nil
	}
	kind := "/blob/main/"
	if strings.HasSuffix(link.Path, "/") {
		kind = "/tree/main/"
	}
	return repository + (&url.URL{Path: kind + source}).String() + fragment, nil
}

// labelAttribute carries the label of a table or a block of code from parse
// to the renderer.
const labelAttribute = "label"

// pictureAttribute carries the picture of a diagram: its file from parse to
// render, and then its URL to the renderer.
const pictureAttribute = "picture"

// blocks renders what goldmark does not render well enough for a keyboard or
// a screen reader. Tables and code can be wider than a phone and scroll by
// themselves, so they can take the focus and have a label.
type blocks struct{}

func (b blocks) RegisterFuncs(register renderer.NodeRendererFuncRegisterer) {
	register.Register(ast.KindFencedCodeBlock, b.code)
	register.Register(ast.KindCodeBlock, b.code)
	register.Register(extast.KindTable, b.table)
	register.Register(extast.KindTaskCheckBox, b.checkBox)
}

// scrolls returns the attributes of an element that scrolls by itself.
func scrolls(node ast.Node) string {
	label, _ := node.AttributeString(labelAttribute)
	return fmt.Sprintf(` role="group" aria-label="%s" tabindex="0"`, html.EscapeString(fmt.Sprint(label)))
}

// code shows a Mermaid diagram as its picture.
func (blocks) code(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	if picture, found := node.AttributeString(pictureAttribute); found {
		label, _ := node.AttributeString(labelAttribute)
		fmt.Fprintf(w, `<p class="diagram"><img src="%s" alt="%s"></p>`+"\n",
			html.EscapeString((&url.URL{Path: picture.(string)}).String()), html.EscapeString(label.(string)))
		return ast.WalkContinue, nil
	}
	class := ""
	if fenced, ok := node.(*ast.FencedCodeBlock); ok {
		if language := fenced.Language(source); language != nil {
			class = ` class="language-` + html.EscapeString(string(language)) + `"`
		}
	}
	fmt.Fprintf(w, "<pre%s><code%s>%s</code></pre>\n",
		scrolls(node), class, html.EscapeString(string(node.Lines().Value(source))))
	return ast.WalkContinue, nil
}

func (blocks) table(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		fmt.Fprintf(w, `<div class="table"%s><table>`+"\n", scrolls(node))
	} else {
		fmt.Fprint(w, "</table>\n</div>\n")
	}
	return ast.WalkContinue, nil
}

// checkBox shows a box that nobody can tick, with a label, since the text
// beside it is not tied to it.
func (blocks) checkBox(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		state := ` aria-label="To do"`
		if node.(*extast.TaskCheckBox).IsChecked {
			state = ` checked aria-label="Done"`
		}
		fmt.Fprintf(w, `<input type="checkbox" disabled%s> `, state)
	}
	return ast.WalkContinue, nil
}
