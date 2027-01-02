package groups_test

import (
	"slices"
	"testing"

	"github.com/isotopp/gonn/internal/groups"
)

// Every site has the control groups, for readers only: the catalogue is what
// groups.yaml names. An entry there gives a control group its description,
// and nothing else.
func TestControlGroupsOfACatalogue(t *testing.T) {
	catalogue, err := groups.NewCatalogue([]groups.Group{
		{Name: "comp.test"}, {Name: "control.cancel", Moderated: true, Description: "Ours"}, {Name: "control.other"}, {Name: "sci.test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	all := compile(t, "*")
	var names []string
	for _, group := range catalogue.ReadableEntries(all) {
		names = append(names, group.Name)
		if found, ok := catalogue.Readable(all, group.Name); !ok || found != group {
			t.Errorf("%s is listed as %+v and found as %+v, %t", group.Name, group, found, ok)
		}
	}
	want := []string{"comp.test", "control.cancel", "control.checkgroups", "control.newgroup", "control.other", "control.rmgroup", "sci.test"}
	if !slices.Equal(names, want) {
		t.Errorf("readable groups %q; want %q", names, want)
	}
	if got, _ := catalogue.Readable(all, "control.cancel"); got != (groups.Group{Name: "control.cancel", Description: "Ours"}) {
		t.Errorf("the control group of an entry is %+v", got)
	}
	if _, found := catalogue.Lookup("control.newgroup"); found || len(catalogue.Entries()) != 4 {
		t.Errorf("the catalogue has groups that groups.yaml does not name: %+v", catalogue.Entries())
	}
	if got := (groups.Catalogue{}).ReadableEntries(all); len(got) != 4 || got[0].Description == "" {
		t.Errorf("control groups of an empty catalogue: %+v", got)
	}
	if _, found := (groups.Catalogue{}).Readable(all, "control.sendsys"); found {
		t.Error("control.sendsys is there")
	}
}

// Rules that do not mention a control group store its messages where they
// store other articles in the same groups. Rules that do mention it decide in
// their order, and no rule set that takes the named groups takes nothing.
func TestStorageOfControlMessages(t *testing.T) {
	for name, test := range map[string]struct {
		rules []string // Each one a pattern, whose number is its destination.
		want  string
	}{
		"a rule for all":                    {[]string{"*"}, "0"},
		"no mention":                        {[]string{"sci.*", "comp.*", "*"}, "1"},
		"no mention, comp left out":         {[]string{"*,!comp.*", "comp.*"}, "1"},
		"no rule for the rest":              {[]string{"comp.*"}, "0"},
		"its own rule":                      {[]string{"control.cancel", "*"}, "0"},
		"a rule for all control groups":     {[]string{"control.*", "comp.*"}, "0"},
		"its own rule too late":             {[]string{"comp.*", "control.cancel"}, "0"},
		"left out before its own rule":      {[]string{"*,!control.*", "control.cancel"}, "1"},
		"another control group's rule":      {[]string{"control.newgroup", "comp.*"}, "1"},
		"left out everywhere":               {[]string{"comp.*,!control.*"}, "0"},
		"left out of the control hierarchy": {[]string{"control.*,!control.cancel", "comp.*"}, "1"},
		"nothing matches":                   {[]string{"sci.*"}, ""},
	} {
		var rules []groups.StorageRule
		for i, expression := range test.rules {
			rules = append(rules, groups.StorageRule{Groups: compile(t, expression), Destination: string(rune('0' + i))})
		}
		got, found := groups.SelectControlDestination(rules, "control.cancel", []string{"comp.test"})
		if got != test.want || found != (test.want != "") {
			t.Errorf("%s: %q, %t; want %q", name, got, found, test.want)
		}
	}
}
