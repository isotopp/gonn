package publicdocs

import (
	"io/fs"
	"os"
	"testing"

	"gonn/internal/handbooks"
)

// allowed has the names in docs/ that belong to somebody, each with the reason
// why it may be there. Use a reserved name, such as news.example.net, wherever
// one will do.
var allowed = map[string]string{
	"github.com":       "public pages of other projects, and gonn's own",
	"ghcr.io":          "the registry with gonn's container image",
	"docker.io":        "the registry of the Alpine image that has a current sqlite3",
	"httpd.apache.org": "the manual of Apache",
	"gnupg.org":        "the source of the GnuPG in the image, which its licence wants named",
	"www.w3.org":       "the namespace of SVG pictures",

	// INN's public list of moderators, which the format of nnrp/moderators
	// comes from. Operators are meant to use these addresses.
	"moderators.isc.org":                       "the forwarding service for moderated groups",
	"%s@moderators.isc.org":                    "its template",
	"comp-lang-c-moderated@moderators.isc.org": "the template filled in, for a group in the examples",
	"%s@fido7.org":                             "a template of that list",
	"news-moderator-%s@perl.org":               "a template of that list",
	"%s@moderators.fj-news.org":                "a template of that list",
	"%s@news.medlux.ru":                        "a template of that list",
	"%s@nl.news-admin.org":                     "a template of that list",
	"%s@moderators.relcom.ru":                  "a template of that list",
	"%s@arnes.si":                              "a template of that list",
	"%s@moderators.dana.de":                    "the template that the administration of de.* recommends",
	"moderators-request@isc.org":               "where corrections for moderators.isc.org go, as that list says",
}

func TestDocsHaveNothingThatMustNotBePublic(t *testing.T) {
	t.Parallel()
	// A handbook need not be in docs/. All of docs/ is read too, with its Go
	// files, since everything there counts as public.
	trees := map[string]fs.FS{"docs": os.DirFS("../../docs")}
	for _, book := range handbooks.Published {
		if book.Source != "docs" {
			trees[book.Source] = book.Files
		}
	}
	for directory, tree := range trees {
		findings, err := Scan(tree, allowed)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range findings {
			t.Errorf("%s/%s", directory, f)
		}
	}
}
