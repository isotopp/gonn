package threads_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/threads"
)

func TestReferences(t *testing.T) {
	t.Parallel()
	var many []string
	for i := range 100 {
		many = append(many, fmt.Sprintf("<%d@x>", i))
	}
	for _, c := range []struct {
		references, inReplyTo string
		want                  []string
	}{
		{"", "", nil},
		{"<a@x>  <b@x>", "<c@x>", []string{"<a@x>", "<b@x>"}},
		{"none", "<c@x> from <d@x>", []string{"<c@x>"}},
		{strings.Join(many, " "), "", append([]string{"<0@x>"}, many[71:]...)},
	} {
		if got := threads.References(c.references, c.inReplyTo); !slices.Equal(got, c.want) {
			t.Errorf("References(%.20q, %q) = %q; want %q", c.references, c.inReplyTo, got, c.want)
		}
	}
}
