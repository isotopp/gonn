package groups_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/groups"
)

// Only a pattern that names junk or spam shows it. A site that carries an ordinary
// group of that name shows it as any other.
func TestWhoSeesAnOwnGroup(t *testing.T) {
	for _, own := range []string{groups.Junk, groups.Spam} {
		for expression, want := range map[string]struct{ junk, ordinary bool }{
			"":                  {},
			"*":                 {false, true},
			"*,!junk":           {},
			"*,junk":            {true, true},
			"junk":              {true, true},
			"junk,!*":           {true, true},
			"junk,!junk":        {},
			"*,junk.*":          {false, true},
			"junk.*":            {},
			"local.*":           {},
			"local.*,!*,junk":   {true, true},
			"*,Junk,local.junk": {false, true},
		} {
			expression = strings.ReplaceAll(expression, "junk", own)
			policy := compile(t, expression)
			sees := func(name string, catalogue groups.Catalogue, want bool) {
				t.Helper()
				_, found := catalogue.Readable(policy, own)
				listed := slices.ContainsFunc(catalogue.ReadableEntries(policy), func(g groups.Group) bool { return g.Name == own })
				if found != want || listed != want {
					t.Errorf("%q, %s: found %t, listed %t; want %t", expression, name, found, listed, want)
				}
			}
			ordinary, err := groups.NewCatalogue([]groups.Group{{Name: own}})
			if err != nil {
				t.Fatal(err)
			}
			sees("off", groups.Catalogue{}, false)
			sees("on", groups.Catalogue{}.WithOwn(own), want.junk)
			sees("carried", ordinary, want.ordinary)
			sees("carried and on", ordinary.WithOwn(own), want.ordinary)
		}
		if _, carried := (groups.Catalogue{}).WithOwn(own).Lookup(own); carried {
			t.Errorf("%s is a carried group", own)
		}
	}
}
