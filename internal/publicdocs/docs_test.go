package publicdocs

import (
	"os"
	"testing"
)

// allowed has the names in docs/ that belong to somebody, each with the reason
// why it may be there. Use a reserved name, such as news.example.net, wherever
// one will do.
var allowed = map[string]string{
	"github.com":       "public pages of other projects, and gonn's own",
	"httpd.apache.org": "the manual of Apache",
	"www.w3.org":       "the namespace of SVG pictures",

	// INN's public list of moderators, which the format of nnrp/moderators
	// comes from. Operators are meant to use these addresses.
	"moderators.isc.org":                       "the forwarding service for moderated groups",
	"%s@moderators.isc.org":                    "its template",
	"comp-lang-c-moderated@moderators.isc.org": "the template filled in, for a group in the examples",
	"%s@fido7.org":                             "a template of that list",
	"news-moderator-%s@perl.org":               "a template of that list",
}

func TestDocsHaveNothingThatMustNotBePublic(t *testing.T) {
	t.Parallel()
	findings, err := Scan(os.DirFS("../../docs"), allowed)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range findings {
		t.Errorf("docs/%s", f)
	}
}
