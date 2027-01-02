package admission_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isotopp/gonn/internal/admission"
	"github.com/isotopp/gonn/internal/groups"
)

func TestFindGroups(t *testing.T) {
	t.Parallel()
	catalogue, err := groups.NewCatalogue([]groups.Group{
		{Name: "comp.lang.c++", Description: "The C++ language"},
		{Name: "comp.lang.go", Description: "Über Go"},
		{Name: "local.Review", Moderated: true, Submission: groups.SubmissionPlain},
		{Name: "local.test", Description: "Test, not in Go"},
	})
	if err != nil {
		t.Fatal(err)
	}
	service := admission.New(admission.Options{Site: t.TempDir(), Groups: catalogue})
	for _, c := range []struct {
		filter, after, limit string
		names                string
		found, before        int
	}{
		{"", "", "10", "comp.lang.c++ comp.lang.go local.Review local.test", 4, 0},
		{"", "", "2", "comp.lang.c++ comp.lang.go", 4, 0},
		{"", "comp.lang.go", "2", "local.Review local.test", 4, 2},
		{"", "local.test", "2", "", 4, 4},
		{"", "comp.lang.d", "1", "comp.lang.go", 4, 1}, // The group was removed after the page before.
		{"GO", "", "10", "comp.lang.go local.test", 2, 0},
		{" go  LANG ", "", "10", "comp.lang.go", 1, 0}, // Name and description together.
		{"über", "", "10", "comp.lang.go", 1, 0},
		{"review", "", "10", "local.Review", 1, 0},
		{"go", "comp.lang.go", "1", "local.test", 2, 1},
		{"nothing", "", "10", "", 0, 0},
	} {
		page, err := service.FindGroups([]string{c.filter, c.after, c.limit})
		var names []string
		for _, group := range page.Groups {
			names = append(names, group.Name)
		}
		if err != nil || strings.Join(names, " ") != c.names || page.Carried != 4 || page.Found != c.found || page.Before != c.before {
			t.Errorf("%q after %q: %+v, %v", c.filter, c.after, page, err)
		}
	}
	// The tests of the web admin app use this answer.
	page, err := service.FindGroups([]string{"l", "comp.lang.c++", "2"})
	if err != nil {
		t.Fatal(err)
	}
	example, err := os.ReadFile(filepath.Join("..", "adminapi", "examples", "groups.json"))
	if err != nil {
		t.Fatal(err)
	}
	var want admission.GroupPage
	if err := json.Unmarshal(example, &want); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(page) != fmt.Sprint(want) {
		got, _ := json.Marshal(page)
		t.Errorf("the answer is not the example:\n%s", got)
	}
	if none, err := json.Marshal(admission.GroupPage{Groups: []admission.ListedGroup{}}); err != nil || string(none) != `{"groups":[],"carried":0,"found":0,"before":0}` {
		t.Errorf("%s, %v", none, err)
	}
	for _, args := range [][]string{nil, {"", ""}, {"", "", "x"}, {"", "", "0"}, {"", "", "1001"}} {
		if _, err := service.FindGroups(args); err == nil {
			t.Errorf("%q was taken", args)
		}
	}
}

func TestPlanRemoval(t *testing.T) {
	t.Parallel()
	s := newReviewSite(t, 1)
	s.carry("local.test")
	text, err := s.service.PlanRemoval([]string{"local.test"})
	if err != nil || !strings.Contains(text, "Readers no longer see the group") || !strings.HasSuffix(text, "again.\n") {
		t.Errorf("%q, %v", text, err)
	}
	if list := s.listGroups(); len(list.Groups) != 1 {
		t.Errorf("the plan removed the group: %+v", list)
	}
	for name, want := range map[string]string{"control.cancel": "is a control group", "local.none": "is not carried"} {
		if _, err := s.service.PlanRemoval([]string{name}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	one, err := s.service.ListGroups([]string{"local.test"})
	if err != nil || len(one.Groups) != 1 || one.Groups[0].Name != "local.test" {
		t.Errorf("one group: %+v, %v", one, err)
	}
	if none, err := s.service.ListGroups([]string{"local.none"}); err != nil || none.Groups == nil || len(none.Groups) != 0 {
		t.Errorf("no group: %+v, %v", none, err)
	}
}

// The web admin interface asks this while somebody types.
func BenchmarkFindGroups(b *testing.B) {
	entries := make([]groups.Group, 50_000)
	for i := range entries {
		entries[i] = groups.Group{Name: fmt.Sprintf("h%d.part%d.group%d", i%200, i%1000, i), Description: fmt.Sprintf("Discussion number %d of this and that", i)}
	}
	catalogue, err := groups.NewCatalogue(entries)
	if err != nil {
		b.Fatal(err)
	}
	service := admission.New(admission.Options{Site: b.TempDir(), Groups: catalogue})
	for _, c := range []struct{ name, filter, after string }{
		{"all", "", ""}, {"the middle", "", "h2"}, {"most", "discussion", ""}, {"few", "h7. 9 this", ""}, {"none", "no such group", ""},
	} {
		b.Run(c.name, func(b *testing.B) {
			for b.Loop() {
				if _, err := service.FindGroups([]string{c.filter, c.after, "200"}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
