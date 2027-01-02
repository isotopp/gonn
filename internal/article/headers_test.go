package article_test

import (
	"testing"

	"github.com/isotopp/gonn/internal/article"
)

func TestEncodedHeader(t *testing.T) {
	for _, test := range []struct {
		line   string
		kind   article.HeaderKind
		offset int
	}{
		{"", article.HeaderContinuation, 0},
		{" folded", article.HeaderContinuation, 0},
		{"\tfolded: value", article.HeaderContinuation, 0},
		{"Path: a!b", article.HeaderPath, 5},
		{"PATH:a!b", article.HeaderPath, 5},
		// The obsolete blank before the colon (RFC 5322 section 4.5.8) is
		// refused on receipt, so such a line never names Path or Xref.
		{"Path : a!b", article.HeaderOther, 6},
		{"Xref \t: host group:1", article.HeaderOther, 7},
		{"Xref: host group:1", article.HeaderXref, 5},
		{"xref: host group:1", article.HeaderXref, 5},
		{"Subject: Path: x", article.HeaderOther, 8},
		{"Xref-Extra: x", article.HeaderOther, 11},
		{"no colon here", article.HeaderOther, 0},
		{"Path", article.HeaderPath, 0},
	} {
		kind, offset := article.EncodedHeader([]byte(test.line))
		if kind != test.kind || offset != test.offset {
			t.Errorf("EncodedHeader(%q) = %v, %d; want %v, %d", test.line, kind, offset, test.kind, test.offset)
		}
	}
}
