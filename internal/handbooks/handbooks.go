// Package handbooks turns directories of Markdown into the web pages below
// /handbooks/. It serves nothing: Render returns every finished page and
// file by the path of its URL.
//
// The Markdown is written to be read on GitHub too. Links are relative to
// their file and may lead anywhere in the repository, and headings have the
// addresses that GitHub gives them.
package handbooks

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/isotopp/gonn/docs"
)

// root is where the handbooks are on the web, each in a directory.
const root = "/handbooks/"

// Handbook is a directory of Markdown files and the files they link to.
type Handbook struct {
	// Name is the handbook's directory below /handbooks/.
	Name  string
	Title string
	// Readers says in a sentence whom the handbook is for, for the list of
	// handbooks. Its own pages do not show it.
	Readers string
	Files   fs.FS
	// Source is the directory of Files in gonn's repository. It tells where
	// a link such as ../README.md leads.
	Source string
}

// URL is the address of the handbook's first page.
func (b Handbook) URL() string { return root + b.Name + "/" }

// Published are the handbooks that every site shows.
var Published = []Handbook{{
	Name:    "operator",
	Title:   "Operators' handbook",
	Readers: "For the people who run a gonn site.",
	Files:   docs.Operator,
	Source:  "docs",
}, {
	Name:    "peer",
	Title:   "Handbook for peers",
	Readers: "For administrators of other sites who get news from this one: choose your groups, on the web or with a program.",
	Files:   docs.Peer,
	Source:  "docs/peer",
}, {
	Name:    "reader",
	Title:   "Handbook for readers",
	Readers: "For people with a reader account here: what news is, programs to read it with, the newsreader in the browser, and what a post shows of you.",
	Files:   docs.Reader,
	Source:  "docs/reader",
}}

// File is a finished answer.
type File struct {
	ContentType string
	Body        []byte
}

// Render returns the pages and files of all books by URL path, decoded and
// beginning with /handbooks/. A Markdown file loses its suffix, and README.md
// becomes the address of its directory, which ends with a slash. A directory
// without one gets a list of its files, and /handbooks/ a list of the books.
// stylesheet is the address of the pages' stylesheet.
//
// The error names the file and line of each thing that would not work on the
// web: links and headings that do not exist, and HTML in the Markdown.
func Render(books []Handbook, stylesheet string) (map[string]File, error) {
	library := &library{pages: map[string]*page{}, files: map[string]string{}, out: map[string]File{}}
	for _, book := range books {
		library.add(book)
	}
	for _, shelf := range library.shelves {
		for _, page := range shelf.pages {
			library.finish(shelf, page, stylesheet)
		}
	}
	library.list(stylesheet)
	if err := errors.Join(library.problems...); err != nil {
		return nil, err
	}
	return library.out, nil
}

// library is all handbooks while they are made. Links are found by path in
// the repository, so that they can lead from one handbook to another.
type library struct {
	shelves []*shelf
	// pages has each page by its Markdown file, and by its directory if it
	// stands for one. files has the URLs of the other files.
	pages    map[string]*page
	files    map[string]string
	out      map[string]File
	problems []error
}

// shelf is one handbook with its pages. Its parts are the pages directly in
// the handbook, and each directory there.
type shelf struct {
	Handbook
	pages []*page
	parts []*part
}

// part is a sequence of pages to read one after another: the page of the
// directory, and then the chapters.
type part struct {
	index    *page
	chapters []*page
}

type page struct {
	URL, Title string
	part       *part
	// list is what a directory without a README.md holds.
	list []*link
	// markdown is nil for such a directory.
	markdown *markdown
}

type link struct{ URL, Title string }

func (l *library) add(book Handbook) {
	shelf := &shelf{Handbook: book}
	l.shelves = append(l.shelves, shelf)
	parts := map[string]*part{}
	err := fs.WalkDir(book.Files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		source, url := path.Join(book.Source, name), root+book.Name+"/"+name
		if entry.IsDir() {
			page, err := l.directory(book, name)
			if err != nil {
				return err
			}
			top, _, nested := strings.Cut(name, "/")
			if !nested {
				parts[top] = &part{index: page}
				shelf.parts = append(shelf.parts, parts[top])
			}
			page.part = parts[top]
			shelf.pages = append(shelf.pages, page)
			l.pages[source] = page
			return nil
		}
		if path.Base(name) == "README.md" {
			l.pages[source] = l.pages[path.Dir(source)]
			return nil
		}
		content, err := fs.ReadFile(book.Files, name)
		if err != nil {
			return err
		}
		if path.Ext(name) != ".md" {
			l.files[source] = url
			l.put(url, File{contentType(name), content})
			return nil
		}
		top, _, nested := strings.Cut(name, "/")
		if !nested {
			top = "."
		}
		page := &page{URL: strings.TrimSuffix(url, ".md"), part: parts[top]}
		l.parse(page, source, content)
		page.part.chapters = append(page.part.chapters, page)
		shelf.pages = append(shelf.pages, page)
		l.pages[source] = page
		return nil
	})
	if err != nil {
		l.problems = append(l.problems, fmt.Errorf("handbook %s: %w", book.Name, err))
		return
	}
	for _, page := range shelf.pages {
		for _, link := range page.list {
			if target := l.pages[link.Title]; target != nil {
				*link = linkTo(target)
			} else {
				link.Title = path.Base(link.Title)
			}
		}
	}
	// Parts with nothing but files to copy come after those to read.
	slices.SortStableFunc(shelf.parts[min(1, len(shelf.parts)):], func(a, b *part) int {
		return min(1, len(b.chapters)) - min(1, len(a.chapters))
	})
}

func linkTo(p *page) link { return link{p.URL, p.Title} }

// directory returns the page of a directory: its README.md, or a list.
func (l *library) directory(book Handbook, name string) (*page, error) {
	dir := &page{URL: book.URL()}
	if name != "." {
		dir.URL += name + "/"
	}
	readme := path.Join(name, "README.md")
	content, err := fs.ReadFile(book.Files, readme)
	if err == nil {
		l.parse(dir, path.Join(book.Source, readme), content)
		return dir, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	dir.Title = book.Title
	if name != "." {
		dir.Title = strings.ToUpper(name[:1]) + strings.ReplaceAll(name[1:], "/", ": ")
	}
	entries, err := fs.ReadDir(book.Files, name)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		// The titles of pages are not known yet, so this holds their source.
		dir.list = append(dir.list, &link{dir.URL + entry.Name(), path.Join(book.Source, name, entry.Name())})
	}
	return dir, nil
}

// contentType is plain text for everything but pictures, so that a browser
// shows the examples and never runs them.
func contentType(name string) string {
	if path.Ext(name) == ".svg" {
		return "image/svg+xml"
	}
	return "text/plain; charset=utf-8"
}

func (l *library) put(url string, file File) {
	if _, taken := l.out[url]; taken {
		l.problems = append(l.problems, fmt.Errorf("two files have the address %s", url))
	}
	l.out[url] = file
}

//go:embed page.html
var pageSource string

var pageTemplates = template.Must(template.New("").Parse(pageSource))

// list writes the page that lists the handbooks.
func (l *library) list(stylesheet string) {
	var books []map[string]string
	for _, shelf := range l.shelves {
		books = append(books, map[string]string{"URL": shelf.URL(), "Title": shelf.Title, "Readers": shelf.Readers})
	}
	l.write(root, "list", map[string]any{"Title": "Handbooks", "Of": "gonn", "Stylesheet": stylesheet, "Books": books})
}

// write makes the page at url from a template.
func (l *library) write(url, name string, data map[string]any) {
	var body bytes.Buffer
	if err := pageTemplates.ExecuteTemplate(&body, name, data); err != nil {
		l.problems = append(l.problems, fmt.Errorf("%s: %w", url, err))
	}
	l.put(url, File{"text/html; charset=utf-8", body.Bytes()})
}

// finish writes a page with its navigation. All pages are known by then.
func (l *library) finish(shelf *shelf, p *page, stylesheet string) {
	sequence := append([]*page{p.part.index}, p.part.chapters...)
	place := slices.Index(sequence, p)
	var previous, next *page
	if place > 0 {
		previous = sequence[place-1]
	}
	if place >= 0 && place+1 < len(sequence) {
		next = sequence[place+1]
	}

	type chapter struct {
		link
		Current  string
		Chapters []chapter
	}
	entry := func(of *page) chapter {
		made := chapter{link: linkTo(of)}
		if of == p {
			made.Current = "page"
		}
		return made
	}
	var chapters []chapter
	for _, part := range shelf.parts {
		made := entry(part.index)
		if part == p.part {
			if place < 0 {
				made.Current = "true"
			}
			for _, page := range part.chapters {
				made.Chapters = append(made.Chapters, entry(page))
			}
		}
		chapters = append(chapters, made)
	}

	var text template.HTML
	var headings []heading
	if p.markdown != nil {
		// The renderer escapes the text, and HTML in the Markdown is an error.
		text = template.HTML(l.render(p))
		headings = p.markdown.headings
	}
	l.write(p.URL, "page", map[string]any{
		"Title": p.Title, "Of": shelf.Title, "Stylesheet": stylesheet, "Class": "book",
		"Root": root, "Start": shelf.URL(),
		"Chapters": chapters, "Headings": headings, "Text": text, "List": p.list,
		"Previous": previous, "Next": next,
	})
}
