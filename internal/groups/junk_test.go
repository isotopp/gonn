package groups_test

import (
	"slices"
	"testing"

	"gonn/internal/groups"
)

// Only a pattern that names junk shows it. A site that carries an ordinary group
// of that name shows it as any other.
func TestWhoSeesJunk(t *testing.T) {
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
		policy := compile(t, expression)
		sees := func(name string, catalogue groups.Catalogue, want bool) {
			t.Helper()
			_, found := catalogue.Readable(policy, groups.Junk)
			listed := slices.ContainsFunc(catalogue.ReadableEntries(policy), func(g groups.Group) bool { return g.Name == groups.Junk })
			if found != want || listed != want {
				t.Errorf("%q, %s: found %t, listed %t; want %t", expression, name, found, listed, want)
			}
		}
		ordinary, err := groups.NewCatalogue([]groups.Group{{Name: groups.Junk}})
		if err != nil {
			t.Fatal(err)
		}
		sees("off", groups.Catalogue{}, false)
		sees("on", groups.Catalogue{}.WithJunk(), want.junk)
		sees("carried", ordinary, want.ordinary)
		sees("carried and on", ordinary.WithJunk(), want.ordinary)
	}
	if _, carried := (groups.Catalogue{}).WithJunk().Lookup(groups.Junk); carried {
		t.Error("junk is a carried group")
	}
}
